// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

// The clipboard and the shortcuts on macOS. Every function here runs on the main thread.

#import <Carbon/Carbon.h>
#import <Cocoa/Cocoa.h>

#include <stdlib.h>
#include <string.h>

#include "clip_darwin.h"
#include "_cgo_export.h"

// ---- clipboard ----

// leave puts text on the clipboard as plain text only, for this Mac and not the person's other
// devices. Passing text asks clipboard managers not to keep it.
static BOOL leave(NSString *text, BOOL passing) {
  NSPasteboard *board = NSPasteboard.generalPasteboard;
  [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
  if (text == nil) return NO;
  NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
  [item setString:text forType:NSPasteboardTypeString];
  if (passing) [item setString:@"" forType:@"org.nspasteboard.TransientType"];
  return [board writeObjects:@[ item ]];
}

// incentru_clip_take gives the text copied, for the caller to free, or NULL and why in status.
char *incentru_clip_take(const char *holding, int64_t *mark, int *status) {
  NSPasteboard *board = NSPasteboard.generalPasteboard;
  BOOL has = [board availableTypeFromArray:@[ NSPasteboardTypeString ]] != nil;
  NSString *text = has ? [board stringForType:NSPasteboardTypeString] : nil;
  if (!has || (text != nil && text.length == 0)) {
    *status = CLIP_NO_TEXT;
    return NULL;
  }
  const char *raw = text.UTF8String; // nil when macOS did not let the app read it
  char *out = raw != NULL ? strdup(raw) : NULL;
  if (out == NULL) {
    *status = CLIP_UNREAD;
    return NULL;
  }
  if (holding[0] != '\0' && !leave([NSString stringWithUTF8String:holding], YES)) {
    free(out);
    *status = CLIP_UNREAD;
    return NULL;
  }
  *mark = board.changeCount;
  *status = CLIP_OK;
  return out;
}

int incentru_clip_put(int64_t mark, const char *text) {
  if (NSPasteboard.generalPasteboard.changeCount != mark) return CLIP_CHANGED;
  return leave([NSString stringWithUTF8String:text], NO) ? CLIP_OK : CLIP_UNREAD;
}

// ---- shortcuts ----

static EventHotKeyRef keys[2];
static EventHandlerRef handler;

static OSStatus on_hot_key(EventHandlerCallRef next, EventRef event, void *data) {
  EventHotKeyID id;
  OSStatus err = GetEventParameter(event, kEventParamDirectObject, typeEventHotKeyID, NULL, sizeof(id), NULL, &id);
  if (err != noErr) return err;
  goShortcut((int)id.id);
  return noErr;
}

// key_code is the key that types the letter or digit c on the person's keyboard, or -1.
static int key_code(char c) {
  static const int digits[] = {kVK_ANSI_0, kVK_ANSI_1, kVK_ANSI_2, kVK_ANSI_3, kVK_ANSI_4,
                               kVK_ANSI_5, kVK_ANSI_6, kVK_ANSI_7, kVK_ANSI_8, kVK_ANSI_9};
  if (c >= '0' && c <= '9') return digits[c - '0'];
  int found = -1;
  TISInputSourceRef source = TISCopyCurrentASCIICapableKeyboardLayoutInputSource();
  if (source == NULL) return -1;
  CFDataRef data = TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData);
  if (data != NULL) {
    const UCKeyboardLayout *layout = (const UCKeyboardLayout *)CFDataGetBytePtr(data);
    for (UInt16 code = 0; code < 128 && found < 0; code++) {
      UInt32 dead = 0;
      UniChar typed[4];
      UniCharCount n = 0;
      OSStatus err = UCKeyTranslate(layout, code, kUCKeyActionDisplay, 0, LMGetKbdType(), kUCKeyTranslateNoDeadKeysMask,
                                    &dead, 4, &n, typed);
      if (err == noErr && n == 1 && (typed[0] == c || typed[0] == c - 'A' + 'a')) found = code;
    }
  }
  CFRelease(source);
  return found;
}

// incentru_key_register asks macOS for a shortcut: 1 when it works, 0 when another app has the
// keys, -1 when it cannot be had. It needs no permission from the person.
int incentru_key_register(int which, const char *key, int ctrl, int option, int shift, int cmd) {
  static const int functions[] = {kVK_F1, kVK_F2, kVK_F3, kVK_F4,  kVK_F5,  kVK_F6,
                                  kVK_F7, kVK_F8, kVK_F9, kVK_F10, kVK_F11, kVK_F12};
  int code = -1;
  if (strlen(key) == 1) {
    code = key_code(key[0]);
  } else if (key[0] == 'F' && atoi(key + 1) >= 1 && atoi(key + 1) <= 12) {
    code = functions[atoi(key + 1) - 1];
  }
  if (code < 0) return -1;
  if (handler == NULL) {
    EventTypeSpec pressed = {kEventClassKeyboard, kEventHotKeyPressed};
    if (InstallEventHandler(GetApplicationEventTarget(), on_hot_key, 1, &pressed, NULL, &handler) != noErr) return -1;
  }
  UInt32 held = (ctrl ? controlKey : 0) | (option ? optionKey : 0) | (shift ? shiftKey : 0) | (cmd ? cmdKey : 0);
  EventHotKeyID id = {'incn', (UInt32)which};
  OSStatus err = RegisterEventHotKey((UInt32)code, held, id, GetApplicationEventTarget(), 0, &keys[which]);
  if (err == noErr) return 1;
  keys[which] = NULL;
  return err == eventHotKeyExistsErr ? 0 : -1;
}

void incentru_keys_free(void) {
  for (int i = 0; i < 2; i++) {
    if (keys[i] != NULL) UnregisterEventHotKey(keys[i]);
    keys[i] = NULL;
  }
}
