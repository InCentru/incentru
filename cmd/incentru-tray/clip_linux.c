// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

// The clipboard and the shortcuts on Linux. Every function here runs on the main thread.

#include <gdk/gdkx.h>
#include <gtk/gtk.h>
#include <string.h>

#include "clip_linux.h"
#include "_cgo_export.h"

// ---- clipboard ----

// TAKE_SECONDS is how long another app may take to hand over what was copied from it.
#define TAKE_SECONDS 3

static GtkClipboard *clip;
static uint64_t copies = 1; // counts what others copied; the mark of a copy
static int ours;            // the clipboard holds what this app left there
static int leaving;         // this app is replacing its own text
static int heard;           // the desktop spoke of a change since this app last left a text

int incentru_on_x11(void) { return GDK_IS_X11_DISPLAY(gdk_display_get_default()) ? 1 : 0; }

static void on_owner_change(GtkClipboard *c, GdkEvent *e, gpointer data) {
  heard = 1;
  if (!ours) copies++;
}

static void on_get(GtkClipboard *c, GtkSelectionData *sel, guint info, gpointer text) {
  gtk_selection_data_set_text(sel, text, -1);
}

static void on_clear(GtkClipboard *c, gpointer text) {
  g_free(text);
  if (!leaving) {
    ours = 0;
    copies++;
  }
}

static GtkClipboard *the_clipboard(void) {
  if (clip == NULL) {
    clip = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    g_signal_connect(clip, "owner-change", G_CALLBACK(on_owner_change), NULL);
  }
  return clip;
}

// leave puts text on the clipboard as plain text only. GTK's own call for this does not say when
// another app copies something.
static void leave(const char *text) {
  GtkTargetList *list = gtk_target_list_new(NULL, 0);
  gtk_target_list_add_text_targets(list, 0);
  gint n = 0;
  GtkTargetEntry *targets = gtk_target_table_new_from_list(list, &n);
  char *kept = g_strdup(text);
  heard = 0;
  leaving = 1;
  gboolean ok = gtk_clipboard_set_with_data(the_clipboard(), targets, n, on_get, on_clear, kept);
  leaving = 0;
  if (ok) {
    ours = 1;
    gtk_clipboard_set_can_store(the_clipboard(), targets, n);
  } else {
    ours = 0;
    g_free(kept);
  }
  gtk_target_table_free(targets, n);
  gtk_target_list_unref(list);
}

// A Wayland desktop may refuse the text an app leaves, and does not always say so. It does tell
// the app of every text it takes. So a text counts as left only once the desktop spoke of it.
#define SETTLE_STEP_MS 20
#define SETTLE_STEPS 50

typedef struct {
  void (*then)(int left, gpointer data);
  gpointer data;
  int steps;
} settling;

static gboolean on_settle(gpointer data) {
  settling *s = data;
  int left = ours && (heard || incentru_on_x11());
  if (ours && !left && ++s->steps < SETTLE_STEPS) return G_SOURCE_CONTINUE;
  s->then(left, s->data);
  g_free(s);
  return G_SOURCE_REMOVE;
}

// settle calls then with whether the text this app just left is on the clipboard.
static void settle(void (*then)(int left, gpointer data), gpointer data) {
  settling *s = g_new0(settling, 1);
  s->then = then;
  s->data = data;
  g_timeout_add(incentru_on_x11() ? 0 : SETTLE_STEP_MS, on_settle, s);
}

// ask is one ask for the clipboard's text. The app that owns the text may answer late or never:
// then the ask is over, and an answer that still comes changes nothing.
typedef struct {
  uintptr_t id;
  char *holding;
  char *text; // what was read, while the desktop has yet to take the holding text
  guint timer;
  int over;
} ask;

static void ask_free(ask *a) {
  g_free(a->holding);
  g_free(a->text);
  g_free(a);
}

// ---- the small window on Wayland ----
//
// Wayland gives the clipboard only to the window the person is in, and lets only that one change
// it. So the app shows a small window while it works, which also says what came of it.

#define SAID_SECONDS 4
#define FOCUS_MS 100

static GtkWidget *small, *heading, *line;
static ask *waiting;     // waits for the small window to be the one the person is in
static char *token;      // lets the window come to the front after a shortcut
static guint closing;

static void small_close(void) {
  if (closing != 0) g_source_remove(closing);
  closing = 0;
  if (small != NULL) gtk_widget_hide(small);
}

static gboolean on_said(gpointer data) {
  closing = 0;
  small_close();
  return G_SOURCE_REMOVE;
}

static void on_text(GtkClipboard *c, const char *text, gpointer data);

static gboolean on_ready(gpointer data) {
  gtk_clipboard_request_text(the_clipboard(), on_text, data);
  return G_SOURCE_REMOVE;
}

static void on_active(GObject *w, GParamSpec *p, gpointer data) {
  if (waiting == NULL || !gtk_window_is_active(GTK_WINDOW(small))) return;
  ask *a = waiting;
  waiting = NULL;
  // What the desktop says of the clipboard as the person comes to a window is heard first, so it
  // is not taken for its word on the text left here.
  g_timeout_add(FOCUS_MS, on_ready, a);
}

static gboolean on_small_delete(GtkWidget *w, GdkEvent *e, gpointer data) {
  small_close();
  return TRUE;
}

static gboolean on_small_key(GtkWidget *w, GdkEventKey *e, gpointer data) {
  if (e->keyval != GDK_KEY_Escape) return FALSE;
  small_close();
  return TRUE;
}

static void small_show(void) {
  if (small == NULL) {
    small = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(small), "incentru");
    gtk_window_set_icon_name(GTK_WINDOW(small), "incentru");
    gtk_window_set_resizable(GTK_WINDOW(small), FALSE);
    gtk_window_set_type_hint(GTK_WINDOW(small), GDK_WINDOW_TYPE_HINT_DIALOG);
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_container_set_border_width(GTK_CONTAINER(box), 20);
    heading = gtk_label_new("");
    line = gtk_label_new("");
    PangoAttrList *bold = pango_attr_list_new();
    pango_attr_list_insert(bold, pango_attr_weight_new(PANGO_WEIGHT_BOLD));
    gtk_label_set_attributes(GTK_LABEL(heading), bold);
    pango_attr_list_unref(bold);
    GtkWidget *labels[] = {heading, line};
    for (int i = 0; i < 2; i++) {
      gtk_label_set_line_wrap(GTK_LABEL(labels[i]), TRUE);
      gtk_label_set_max_width_chars(GTK_LABEL(labels[i]), 48);
      gtk_label_set_xalign(GTK_LABEL(labels[i]), 0);
      gtk_container_add(GTK_CONTAINER(box), labels[i]);
    }
    gtk_container_add(GTK_CONTAINER(small), box);
    gtk_widget_show_all(box);
    g_signal_connect(small, "delete-event", G_CALLBACK(on_small_delete), NULL);
    g_signal_connect(small, "key-press-event", G_CALLBACK(on_small_key), NULL);
    g_signal_connect(small, "notify::is-active", G_CALLBACK(on_active), NULL);
  }
  if (closing != 0) g_source_remove(closing);
  closing = 0;
  if (token != NULL) {
    gtk_window_set_startup_id(GTK_WINDOW(small), token);
    g_free(token);
    token = NULL;
  }
  gtk_window_present(GTK_WINDOW(small));
}

void incentru_clip_token(const char *t) {
  g_free(token);
  token = t[0] != '\0' ? g_strdup(t) : NULL;
}

// incentru_clip_say shows what came of it in the small window. It is 0 on X11, where there is no
// such window.
int incentru_clip_say(const char *title, const char *body) {
  if (incentru_on_x11() || small == NULL) return 0;
  gtk_label_set_text(GTK_LABEL(heading), title);
  gtk_label_set_text(GTK_LABEL(line), body);
  gtk_widget_set_visible(line, body[0] != '\0');
  small_show();
  closing = g_timeout_add_seconds(SAID_SECONDS, on_said, NULL);
  return 1;
}

static gboolean on_late(gpointer data) {
  ask *a = data;
  a->over = 1;
  a->timer = 0;
  int asked = a != waiting; // GTK was asked for the text, and calls on_text in the end
  waiting = NULL;
  goClipTaken(a->id, CLIP_UNREAD, NULL, 0);
  if (!asked) ask_free(a);
  return G_SOURCE_REMOVE;
}

// on_taken gives the text once the desktop has taken the holding text.
static void on_taken(int left, gpointer data) {
  ask *a = data;
  goClipTaken(a->id, left ? CLIP_OK : CLIP_UNREAD, a->text, copies);
  ask_free(a);
}

static void on_text(GtkClipboard *c, const char *text, gpointer data) {
  ask *a = data;
  if (a->over) {
    ask_free(a);
    return;
  }
  g_source_remove(a->timer);
  if (text == NULL || text[0] == '\0') {
    goClipTaken(a->id, CLIP_NO_TEXT, NULL, 0);
  } else if (a->holding[0] == '\0') {
    goClipTaken(a->id, CLIP_OK, (char *)text, copies);
  } else {
    a->text = g_strdup(text);
    leave(a->holding);
    settle(on_taken, a);
    return;
  }
  ask_free(a);
}

// doing is what the small window says meanwhile.
void incentru_clip_take(uintptr_t id, const char *holding, const char *doing) {
  ask *a = g_new0(ask, 1);
  a->id = id;
  a->holding = g_strdup(holding);
  a->timer = g_timeout_add_seconds(TAKE_SECONDS, on_late, a);
  if (incentru_on_x11()) {
    gtk_clipboard_request_text(the_clipboard(), on_text, a);
    return;
  }
  // A desktop takes a text only from a window the person came to after the last copy: the small
  // window opens anew each time.
  small_close();
  waiting = a;
  small_show();
  gtk_label_set_text(GTK_LABEL(heading), doing);
  gtk_widget_hide(line);
}

static void on_put(int left, gpointer id) { goClipPut((uintptr_t)id, left ? CLIP_OK : CLIP_UNREAD); }

void incentru_clip_put(uintptr_t id, uint64_t mark, const char *text) {
  if (mark != copies) {
    goClipPut(id, CLIP_CHANGED);
    return;
  }
  leave(text);
  settle(on_put, (gpointer)id);
}

// incentru_clip_keep hands the text this app left to the desktop's clipboard manager, when there
// is one: it would go with the app otherwise.
void incentru_clip_keep(void) {
  if (ours) gtk_clipboard_store(the_clipboard());
}

// ---- shortcuts on X11 ----

#define HELD (ControlMask | Mod1Mask | ShiftMask | Mod4Mask)

typedef struct {
  KeyCode code; // 0 when not asked for
  unsigned int held;
  int down;
} grab;

static grab grabs[2];
static int filtering;

// Caps Lock and Num Lock count as held keys to X: a shortcut is asked for with each of them.
static const unsigned int locks[] = {0, LockMask, Mod2Mask, LockMask | Mod2Mask};

static GdkFilterReturn on_key(GdkXEvent *xevent, GdkEvent *event, gpointer data) {
  XEvent *e = xevent;
  if (e->type != KeyPress && e->type != KeyRelease) return GDK_FILTER_CONTINUE;
  for (int i = 0; i < 2; i++) {
    grab *g = &grabs[i];
    if (g->code == 0 || e->xkey.keycode != g->code) continue;
    if (e->type == KeyRelease) {
      g->down = 0;
      continue;
    }
    if ((e->xkey.state & HELD) != g->held) continue;
    if (!g->down) goShortcut(i); // a key kept down repeats
    g->down = 1;
    return GDK_FILTER_REMOVE;
  }
  return GDK_FILTER_CONTINUE;
}

// incentru_key_grab asks X for a shortcut; it is 0 when another app has the keys.
int incentru_key_grab(int which, const char *key, int ctrl, int alt, int shift, int super) {
  GdkDisplay *display = gdk_display_get_default();
  Display *x = GDK_DISPLAY_XDISPLAY(display);
  KeySym sym = XStringToKeysym(key);
  KeyCode code = sym == NoSymbol ? 0 : XKeysymToKeycode(x, sym);
  if (code == 0) return 0;
  unsigned int held = (ctrl ? ControlMask : 0) | (alt ? Mod1Mask : 0) | (shift ? ShiftMask : 0) | (super ? Mod4Mask : 0);
  gdk_x11_display_error_trap_push(display);
  for (guint i = 0; i < G_N_ELEMENTS(locks); i++) {
    XGrabKey(x, code, held | locks[i], DefaultRootWindow(x), False, GrabModeAsync, GrabModeAsync);
  }
  if (gdk_x11_display_error_trap_pop(display) != 0) {
    gdk_x11_display_error_trap_push(display);
    for (guint i = 0; i < G_N_ELEMENTS(locks); i++) XUngrabKey(x, code, held | locks[i], DefaultRootWindow(x));
    gdk_x11_display_error_trap_pop_ignored(display);
    return 0;
  }
  grabs[which] = (grab){code, held, 0};
  if (!filtering) {
    gdk_window_add_filter(NULL, on_key, NULL);
    filtering = 1;
  }
  return 1;
}

void incentru_keys_free(void) {
  GdkDisplay *display = gdk_display_get_default();
  Display *x = GDK_DISPLAY_XDISPLAY(display);
  gdk_x11_display_error_trap_push(display);
  for (int i = 0; i < 2; i++) {
    if (grabs[i].code == 0) continue;
    for (guint j = 0; j < G_N_ELEMENTS(locks); j++) {
      XUngrabKey(x, grabs[i].code, grabs[i].held | locks[j], DefaultRootWindow(x));
    }
    grabs[i] = (grab){0, 0, 0};
  }
  gdk_x11_display_error_trap_pop_ignored(display);
}
