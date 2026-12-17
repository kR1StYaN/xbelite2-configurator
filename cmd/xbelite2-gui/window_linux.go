package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>

static gboolean no_menu(WebKitWebView *v, WebKitContextMenu *m, GdkEvent *e, WebKitHitTestResult *h, gpointer d) {
	return TRUE;
}

// The page starts its title with '*' while there are unsaved changes.
static gboolean confirm_close(GtkWidget *win, GdkEvent *e, gpointer view) {
	const char *title = webkit_web_view_get_title(WEBKIT_WEB_VIEW(view));
	if (title == NULL || title[0] != '*') return FALSE;
	GtkWidget *d = gtk_message_dialog_new(GTK_WINDOW(win), GTK_DIALOG_MODAL, GTK_MESSAGE_WARNING, GTK_BUTTONS_NONE,
		"Es gibt Änderungen, die noch nicht auf dem Controller gespeichert sind.");
	gtk_dialog_add_buttons(GTK_DIALOG(d), "Zurück", GTK_RESPONSE_CANCEL, "Verwerfen und beenden", GTK_RESPONSE_ACCEPT, NULL);
	gtk_dialog_set_default_response(GTK_DIALOG(d), GTK_RESPONSE_CANCEL);
	int r = gtk_dialog_run(GTK_DIALOG(d));
	gtk_widget_destroy(d);
	return r != GTK_RESPONSE_ACCEPT;
}

static gboolean quit_idle(gpointer d) {
	if (gtk_main_level() > 0) gtk_main_quit();
	return G_SOURCE_REMOVE;
}

static void quit_from_any_thread(void) { g_idle_add(quit_idle, NULL); }

static int run_window(const char *title, const char *url) {
	g_set_prgname("xbelite2-gui"); // Wayland app id, matches the .desktop file
	if (!gtk_init_check(NULL, NULL)) return 0;
	GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(win), title);
	gtk_window_set_icon_name(GTK_WINDOW(win), "xbelite2-gui");
	gtk_window_set_default_size(GTK_WINDOW(win), 1120, 800);
	WebKitWebContext *ctx = webkit_web_context_new_ephemeral();
	GtkWidget *view = webkit_web_view_new_with_context(ctx);
	g_signal_connect(view, "context-menu", G_CALLBACK(no_menu), NULL);
	g_signal_connect(win, "delete-event", G_CALLBACK(confirm_close), view);
	g_signal_connect(win, "destroy", G_CALLBACK(gtk_main_quit), NULL);
	gtk_container_add(GTK_CONTAINER(win), view);
	webkit_web_view_load_uri(WEBKIT_WEB_VIEW(view), url);
	gtk_widget_show_all(win);
	gtk_main();
	return 1;
}
*/
import "C"

import (
	"errors"
	"runtime"
	"unsafe"
)

func init() { runtime.LockOSThread() } // GTK must stay on the main thread

func showWindow(title, url string) error {
	t, u := C.CString(title), C.CString(url)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(u))
	if C.run_window(t, u) == 0 {
		return errors.New("Kein Fenster möglich (keine grafische Sitzung?). Alternative: -browser")
	}
	return nil
}

func closeWindow() { C.quit_from_any_thread() }
