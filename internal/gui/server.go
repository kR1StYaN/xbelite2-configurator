package gui

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"

	"xbelite2-configurator/internal/protocol"
)

//go:embed static
var static embed.FS

const tokenHeader = "X-Token"

// Server serves the page and its API. Every API call needs the token, which
// only the window that opened the page knows, so other local users and
// websites cannot reach the controller through it.
type Server struct {
	session *Session
	setup   func() error // asks for the password and installs the udev rule
	host    string       // expected Host header; blocks DNS rebinding
	Token   string
}

func NewServer(s *Session, setup func() error, host string) *Server {
	return &Server{session: s, setup: setup, host: host, Token: rand.Text()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(files))

	api := func(pattern string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(tokenHeader)), []byte(s.Token)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			v, err := h(r)
			code := http.StatusOK
			if err != nil {
				code = http.StatusInternalServerError
				if errors.Is(err, errBadInput) {
					code = http.StatusBadRequest
				}
				v = map[string]string{"error": err.Error()}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	done := map[string]bool{"ok": true}

	api("GET /api/meta", func(*http.Request) (any, error) {
		defaults := make([]int, len(protocol.Inputs))
		for i, in := range protocol.Inputs {
			defaults[i] = int(in.Default)
		}
		outputs := make([]int, len(protocol.OutputOrder))
		for i, o := range protocol.OutputOrder {
			outputs[i] = int(o)
		}
		return map[string]any{"defaults": defaults, "outputs": outputs}, nil
	})
	api("GET /api/state", func(*http.Request) (any, error) { return s.session.State(), nil })
	api("GET /api/live", func(*http.Request) (any, error) { return s.session.Live(), nil })
	api("POST /api/save", func(r *http.Request) (any, error) {
		var p Profile
		if err := decodeBody(r, &p); err != nil {
			return nil, err
		}
		return s.session.Save(p)
	})
	api("GET /api/backups", func(*http.Request) (any, error) { return s.session.backups.List() })
	api("POST /api/restore", func(r *http.Request) (any, error) {
		var req struct{ ID string }
		if err := decodeBody(r, &req); err != nil {
			return nil, err
		}
		return s.session.Restore(req.ID)
	})
	api("POST /api/preview", func(r *http.Request) (any, error) {
		var req struct{ Color string } // "" ends the preview
		if err := decodeBody(r, &req); err != nil {
			return nil, err
		}
		if req.Color == "" {
			return done, s.session.EndPreview()
		}
		return done, s.session.Preview(req.Color)
	})
	api("POST /api/rumble", func(*http.Request) (any, error) { return done, s.session.Rumble() })
	api("POST /api/setup", func(*http.Request) (any, error) { return done, s.setup() })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return errors.Join(errBadInput, err)
	}
	return nil
}
