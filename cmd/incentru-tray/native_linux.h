// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

#include <stdint.h>

int incentru_gtk_init(void);
void incentru_gtk_main(void);
void incentru_gtk_quit(void);
void incentru_dispatch(uintptr_t id);
void incentru_window_show(const char *link, const char *origin, const char *script, const char *data_dir,
                          int width, int height);
void incentru_window_eval(const char *js);
