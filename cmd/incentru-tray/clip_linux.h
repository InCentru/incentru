// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

#pragma once

#include <stdint.h>

// What came of an ask for the clipboard's text.
enum { CLIP_OK = 0, CLIP_NO_TEXT = 1, CLIP_UNREAD = 2, CLIP_CHANGED = 3 };

int incentru_on_x11(void);
void incentru_clip_take(uintptr_t id, const char *holding, const char *doing);
void incentru_clip_put(uintptr_t id, uint64_t mark, const char *text);
void incentru_clip_keep(void);
void incentru_clip_token(const char *token);
int incentru_clip_say(const char *title, const char *body);
int incentru_key_grab(int which, const char *key, int ctrl, int alt, int shift, int super);
void incentru_keys_free(void);
