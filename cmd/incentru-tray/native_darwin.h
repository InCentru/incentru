// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

#include <stdint.h>

void incentru_dispatch(uintptr_t id);
void incentru_window_show(const char *link, const char *origin, const char *script, const char *labels,
                          int width, int height, const void *icon, int icon_len);
void incentru_window_eval(const char *js);
int incentru_notify_init(const char *approve, const char *open);
int incentru_notify(const char *id, const char *title, const char *body, int approvable);
void incentru_apple_events(void);
