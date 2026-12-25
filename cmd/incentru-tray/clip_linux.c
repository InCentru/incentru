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

// takeSeconds is how long another app may take to hand over what was copied from it.
#define TAKE_SECONDS 3

static GtkClipboard *clip;
static uint64_t copies = 1; // counts what others copied; the mark of a copy
static int ours;            // the clipboard holds what this app left there
static int leaving;         // this app is replacing its own text

int incentru_on_x11(void) { return GDK_IS_X11_DISPLAY(gdk_display_get_default()) ? 1 : 0; }

static void on_owner_change(GtkClipboard *c, GdkEvent *e, gpointer data) {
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
static int leave(const char *text) {
  GtkTargetList *list = gtk_target_list_new(NULL, 0);
  gtk_target_list_add_text_targets(list, 0);
  gint n = 0;
  GtkTargetEntry *targets = gtk_target_table_new_from_list(list, &n);
  char *kept = g_strdup(text);
  leaving = 1;
  gboolean ok = gtk_clipboard_set_with_data(the_clipboard(), targets, n, on_get, on_clear, kept);
  leaving = 0;
  if (ok) {
    ours = 1;
    gtk_clipboard_set_can_store(the_clipboard(), targets, n);
  } else {
    g_free(kept);
  }
  gtk_target_table_free(targets, n);
  gtk_target_list_unref(list);
  return ok ? 1 : 0;
}

// ask is one ask for the clipboard's text. The app that owns the text may answer late or never:
// then the ask is over, and an answer that still comes changes nothing.
typedef struct {
  uintptr_t id;
  char *holding;
  guint timer;
  int over;
} ask;

static void ask_free(ask *a) {
  g_free(a->holding);
  g_free(a);
}

static gboolean on_late(gpointer data) {
  ask *a = data;
  a->over = 1;
  a->timer = 0;
  goClipTaken(a->id, CLIP_UNREAD, NULL, 0);
  return G_SOURCE_REMOVE; // on_text frees a: GTK always calls it in the end
}

static void on_text(GtkClipboard *c, const char *text, gpointer data) {
  ask *a = data;
  if (!a->over) {
    g_source_remove(a->timer);
    int status = CLIP_OK;
    if (text == NULL || text[0] == '\0') {
      status = CLIP_NO_TEXT;
    } else if (a->holding[0] != '\0' && !leave(a->holding)) {
      status = CLIP_UNREAD;
    }
    goClipTaken(a->id, status, (char *)text, copies);
  }
  ask_free(a);
}

void incentru_clip_take(uintptr_t id, const char *holding) {
  ask *a = g_new0(ask, 1);
  a->id = id;
  a->holding = g_strdup(holding);
  a->timer = g_timeout_add_seconds(TAKE_SECONDS, on_late, a);
  gtk_clipboard_request_text(the_clipboard(), on_text, a);
}

int incentru_clip_put(uint64_t mark, const char *text) {
  if (mark != copies) return CLIP_CHANGED;
  return leave(text) ? CLIP_OK : CLIP_UNREAD;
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
