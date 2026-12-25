// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

#pragma once

#include <stdint.h>

// What came of an ask for the clipboard's text.
enum { CLIP_OK = 0, CLIP_NO_TEXT = 1, CLIP_UNREAD = 2, CLIP_CHANGED = 3 };

char *incentru_clip_take(const char *holding, int64_t *mark, int *status);
int incentru_clip_put(int64_t mark, const char *text);
int incentru_key_register(int which, const char *key, int ctrl, int option, int shift, int cmd);
void incentru_keys_free(void);
