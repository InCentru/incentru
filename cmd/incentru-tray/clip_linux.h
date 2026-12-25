// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

#pragma once

#include <stdint.h>

// What came of an ask for the clipboard's text.
enum { CLIP_OK = 0, CLIP_NO_TEXT = 1, CLIP_UNREAD = 2, CLIP_CHANGED = 3 };

int incentru_on_x11(void);
void incentru_clip_take(uintptr_t id, const char *holding);
int incentru_clip_put(uint64_t mark, const char *text);
void incentru_clip_keep(void);
int incentru_key_grab(int which, const char *key, int ctrl, int alt, int shift, int super);
void incentru_keys_free(void);
