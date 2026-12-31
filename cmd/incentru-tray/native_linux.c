// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

// The app's window on Linux: a GTK 3 window that shows the Client in WebKitGTK. Every function
// here runs on the main thread, where gtk_main runs.

#include <gtk/gtk.h>
#include <string.h>
#include <webkit2/webkit2.h>

#include "native_linux.h"
#include "_cgo_export.h"

static GtkWidget *window;
static WebKitWebView *view;
static char *origin;

int incentru_gtk_init(void) {
  static int ready = -1;  // GLib takes the application's name only once
  if (ready < 0) {
    g_set_prgname("incentru");
    g_set_application_name("incentru");
    ready = gtk_init_check(NULL, NULL) ? 1 : 0;
  }
  return ready;
}

void incentru_gtk_main(void) { gtk_main(); }

void incentru_gtk_quit(void) { gtk_main_quit(); }

static gboolean dispatched(gpointer data) {
  goDispatch((uintptr_t)data);
  return G_SOURCE_REMOVE;
}

void incentru_dispatch(uintptr_t id) { g_idle_add(dispatched, (gpointer)id); }

// inside says uri is a page of the Client the window shows.
static int inside(const char *uri) {
  size_t n = origin ? strlen(origin) : 0;
  return n > 0 && strncmp(uri, origin, n) == 0 && (uri[n] == '\0' || uri[n] == '/' || uri[n] == '?' || uri[n] == '#');
}

static gboolean on_decide_policy(WebKitWebView *v, WebKitPolicyDecision *d, WebKitPolicyDecisionType type, gpointer data) {
  if (type == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) {
    // What the window cannot show, it does not save either: files go through the page script.
    if (!webkit_response_policy_decision_is_mime_type_supported(WEBKIT_RESPONSE_POLICY_DECISION(d))) {
      webkit_policy_decision_ignore(d);
      return TRUE;
    }
    return FALSE;
  }
  WebKitNavigationAction *a = webkit_navigation_policy_decision_get_navigation_action(WEBKIT_NAVIGATION_POLICY_DECISION(d));
  const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(a));
  if (uri == NULL) {
    webkit_policy_decision_ignore(d);
    return TRUE;
  }
  if (type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION &&
      (inside(uri) || strcmp(uri, "about:blank") == 0 || (strncmp(uri, "blob:", 5) == 0 && inside(uri + 5)))) {
    return FALSE;
  }
  // Other sites, and every new window, open in the browser.
  webkit_policy_decision_ignore(d);
  goOpenOutside((char *)uri);
  return TRUE;
}

static void on_message(WebKitUserContentManager *m, WebKitJavascriptResult *r, gpointer data) {
  char *s = jsc_value_to_string(webkit_javascript_result_get_js_value(r));
  goPageMessage(s);
  g_free(s);
}

// on_delete hides the window instead of closing it, and keeps its size for the next start.
static gboolean on_delete(GtkWidget *w, GdkEvent *e, gpointer data) {
  int width, height;
  gtk_window_get_size(GTK_WINDOW(w), &width, &height);
  goWindowHidden(width, height, 0, 0);
  gtk_widget_hide(w);
  return TRUE;
}

static void create(const char *script, const char *data_dir, int width, int height) {
  char *cache = g_build_filename(data_dir, "cache", NULL);
  WebKitWebsiteDataManager *data =
      webkit_website_data_manager_new("base-data-directory", data_dir, "base-cache-directory", cache, NULL);
  g_free(cache);
  WebKitWebContext *context = webkit_web_context_new_with_website_data_manager(data);
  WebKitUserContentManager *content = webkit_user_content_manager_new();
  webkit_user_content_manager_register_script_message_handler(content, "incentru");
  g_signal_connect(content, "script-message-received::incentru", G_CALLBACK(on_message), NULL);
  WebKitUserScript *s = webkit_user_script_new(script, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                                               WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
  webkit_user_content_manager_add_script(content, s);
  webkit_user_script_unref(s);

  view = WEBKIT_WEB_VIEW(g_object_new(WEBKIT_TYPE_WEB_VIEW, "web-context", context, "user-content-manager", content, NULL));
  g_signal_connect(view, "decide-policy", G_CALLBACK(on_decide_policy), NULL);

  window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
  gtk_window_set_title(GTK_WINDOW(window), "incentru");
  gtk_window_set_icon_name(GTK_WINDOW(window), "incentru");
  gtk_window_set_default_size(GTK_WINDOW(window), width, height);
  gtk_container_add(GTK_CONTAINER(window), GTK_WIDGET(view));
  g_signal_connect(window, "delete-event", G_CALLBACK(on_delete), NULL);
}

void incentru_window_show(const char *link, const char *new_origin, const char *script, const char *data_dir,
                          int width, int height) {
  if (window == NULL) {
    create(script, data_dir, width, height);
  }
  if (link != NULL && link[0] != '\0') {
    g_free(origin);
    origin = g_strdup(new_origin);
    webkit_web_view_load_uri(view, link);
  }
  gtk_widget_show_all(window);
  gtk_window_present(GTK_WINDOW(window));
}

#pragma GCC diagnostic ignored "-Wdeprecated-declarations"
void incentru_window_eval(const char *js) {
  if (view != NULL) {
    webkit_web_view_run_javascript(view, js, NULL, NULL, NULL);
  }
}
