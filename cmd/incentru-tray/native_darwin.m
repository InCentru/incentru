// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

// The app's window on macOS: an NSWindow that shows the Client in WKWebView, and notifications
// with buttons. Every function here runs on the main thread, where the menu bar's run loop runs.

#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>
#import <WebKit/WebKit.h>

#include "native_darwin.h"
#include "_cgo_export.h"

static void dispatched(void *data) { goDispatch((uintptr_t)data); }

void incentru_dispatch(uintptr_t id) { dispatch_async_f(dispatch_get_main_queue(), (void *)id, dispatched); }

// IncentruEvents receives the Apple events macOS sends the app: an incentru:// link opened in
// another app, and the app opened again while it runs, which starts no second process.
@interface IncentruEvents : NSObject
@end

@implementation IncentruEvents
- (void)openURL:(NSAppleEventDescriptor *)event withReply:(NSAppleEventDescriptor *)reply {
  NSString *url = [[event paramDescriptorForKeyword:keyDirectObject] stringValue];
  if (url != nil) goOpenLink((char *)url.UTF8String);
}
- (void)reopen:(NSAppleEventDescriptor *)event withReply:(NSAppleEventDescriptor *)reply {
  goReopen();
}
- (void)willFinishLaunching:(NSNotification *)note {
  // Installed here, as AppKit installs its own handlers when it starts.
  NSAppleEventManager *m = [NSAppleEventManager sharedAppleEventManager];
  [m setEventHandler:self andSelector:@selector(openURL:withReply:) forEventClass:kInternetEventClass andEventID:kAEGetURL];
  [m setEventHandler:self andSelector:@selector(reopen:withReply:) forEventClass:kCoreEventClass andEventID:kAEReopenApplication];
}
@end

static IncentruEvents *events;

void incentru_apple_events(void) {
  [NSApplication sharedApplication];
  events = [IncentruEvents new];
  [[NSNotificationCenter defaultCenter] addObserver:events
                                           selector:@selector(willFinishLaunching:)
                                               name:NSApplicationWillFinishLaunchingNotification
                                             object:nil];
}

@interface IncentruWindow : NSObject <NSWindowDelegate, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler>
@property(strong) NSWindow *window;
@property(strong) WKWebView *view;
@property(copy) NSString *origin;
@end

@implementation IncentruWindow

// inside says url is a page of the Client the window shows.
- (BOOL)inside:(NSURL *)url {
  NSString *s = url.absoluteString;
  if ([s isEqualToString:@"about:blank"]) return YES;
  if ([s hasPrefix:@"blob:"]) s = [s substringFromIndex:5];
  if (self.origin.length == 0 || ![s hasPrefix:self.origin]) return NO;
  if (s.length == self.origin.length) return YES;
  unichar c = [s characterAtIndex:self.origin.length];
  return c == '/' || c == '?' || c == '#';
}

- (void)webView:(WKWebView *)v decidePolicyForNavigationAction:(WKNavigationAction *)a
    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
  NSURL *url = a.request.URL;
  if (a.targetFrame != nil && [self inside:url]) {
    decide(WKNavigationActionPolicyAllow);
    return;
  }
  // Other sites, and every new window, open in the browser.
  decide(WKNavigationActionPolicyCancel);
  goOpenOutside((char *)url.absoluteString.UTF8String);
}

- (void)webView:(WKWebView *)v decidePolicyForNavigationResponse:(WKNavigationResponse *)r
    decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
  decide(r.canShowMIMEType ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}

- (WKWebView *)webView:(WKWebView *)v createWebViewWithConfiguration:(WKWebViewConfiguration *)c
    forNavigationAction:(WKNavigationAction *)a windowFeatures:(WKWindowFeatures *)f {
  goOpenOutside((char *)a.request.URL.absoluteString.UTF8String);
  return nil;
}

- (void)userContentController:(WKUserContentController *)c didReceiveScriptMessage:(WKScriptMessage *)m {
  if ([m.body isKindOfClass:[NSString class]]) goPageMessage((char *)[(NSString *)m.body UTF8String]);
}

// Closing the window hides it; the app keeps running in the menu bar, and leaves the Dock.
- (BOOL)windowShouldClose:(NSWindow *)w {
  [w orderOut:nil];
  NSRect f = w.frame;
  goWindowHidden((int)f.size.width, (int)f.size.height, (int)f.origin.x, (int)f.origin.y);
  [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
  return NO;
}

- (void)quit:(id)sender { goQuit(); }

@end

static IncentruWindow *shown;

static NSMenuItem *menuItem(NSString *title, SEL action, NSString *key, NSEventModifierFlags mods, id target) {
  NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:key];
  it.keyEquivalentModifierMask = mods;
  it.target = target;
  return it;
}

// mainMenu is the menu bar's menu while the window is in front: without its Edit items, copy
// and paste do not work in the page.
static NSMenu *mainMenu(NSArray<NSString *> *l, id target) {
  NSString *(^at)(NSUInteger, NSString *) = ^(NSUInteger i, NSString *fallback) {
    return i < l.count && l[i].length > 0 ? l[i] : fallback;
  };
  NSEventModifierFlags cmd = NSEventModifierFlagCommand;
  NSMenu *bar = [[NSMenu alloc] init];
  NSMenu *app = [[NSMenu alloc] initWithTitle:@"incentru"];
  [app addItem:menuItem(at(0, @"Hide incentru"), @selector(hide:), @"h", cmd, NSApp)];
  [app addItem:[NSMenuItem separatorItem]];
  [app addItem:menuItem(at(1, @"Quit incentru"), @selector(quit:), @"q", cmd, target)];
  NSMenu *edit = [[NSMenu alloc] initWithTitle:at(2, @"Edit")];
  [edit addItem:menuItem(at(3, @"Undo"), @selector(undo:), @"z", cmd, nil)];
  [edit addItem:menuItem(at(4, @"Redo"), @selector(redo:), @"z", cmd | NSEventModifierFlagShift, nil)];
  [edit addItem:[NSMenuItem separatorItem]];
  [edit addItem:menuItem(at(5, @"Cut"), @selector(cut:), @"x", cmd, nil)];
  [edit addItem:menuItem(at(6, @"Copy"), @selector(copy:), @"c", cmd, nil)];
  [edit addItem:menuItem(at(7, @"Paste"), @selector(paste:), @"v", cmd, nil)];
  [edit addItem:menuItem(at(8, @"Select all"), @selector(selectAll:), @"a", cmd, nil)];
  NSMenu *win = [[NSMenu alloc] initWithTitle:at(9, @"Window")];
  [win addItem:menuItem(at(10, @"Close window"), @selector(performClose:), @"w", cmd, nil)];
  for (NSMenu *m in @[ app, edit, win ]) {
    NSMenuItem *top = [[NSMenuItem alloc] init];
    top.submenu = m;
    [bar addItem:top];
  }
  return bar;
}

static void create(const char *script, NSArray<NSString *> *labels, int width, int height) {
  shown = [[IncentruWindow alloc] init];
  WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
  WKUserScript *s = [[WKUserScript alloc] initWithSource:[NSString stringWithUTF8String:script]
                                           injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                        forMainFrameOnly:YES];
  [config.userContentController addUserScript:s];
  [config.userContentController addScriptMessageHandler:shown name:@"incentru"];
  shown.view = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, width, height) configuration:config];
  shown.view.navigationDelegate = shown;
  shown.view.UIDelegate = shown;

  NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable |
                            NSWindowStyleMaskResizable;
  shown.window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, width, height)
                                             styleMask:style
                                               backing:NSBackingStoreBuffered
                                                 defer:NO];
  shown.window.title = @"incentru";
  shown.window.releasedWhenClosed = NO;
  shown.window.contentView = shown.view;
  shown.window.delegate = shown;
  shown.window.minSize = NSMakeSize(480, 360);
  [shown.window center];
  [shown.window setFrameAutosaveName:@"incentru"];
  NSApp.mainMenu = mainMenu(labels, shown);
}

void incentru_window_show(const char *link, const char *origin, const char *script, const char *labels,
                          int width, int height, const void *icon, int icon_len) {
  if (shown == nil) {
    NSArray<NSString *> *l = [[NSString stringWithUTF8String:labels] componentsSeparatedByString:@"\n"];
    create(script, l, width, height);
    if (icon_len > 0) {
      NSImage *img = [[NSImage alloc] initWithData:[NSData dataWithBytes:icon length:icon_len]];
      if (img != nil) NSApp.applicationIconImage = img;
    }
  }
  if (link != NULL && link[0] != '\0') {
    shown.origin = [NSString stringWithUTF8String:origin];
    NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:link]];
    if (url != nil) [shown.view loadRequest:[NSURLRequest requestWithURL:url]];
  }
  [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
  [shown.window makeKeyAndOrderFront:nil];
  [NSApp activateIgnoringOtherApps:YES];
}

void incentru_window_eval(const char *js) {
  if (shown != nil) [shown.view evaluateJavaScript:[NSString stringWithUTF8String:js] completionHandler:nil];
}

// ---- notifications ----

@interface IncentruNotices : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation IncentruNotices
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
    didReceiveNotificationResponse:(UNNotificationResponse *)r
             withCompletionHandler:(void (^)(void))done {
  NSString *action = [r.actionIdentifier isEqualToString:@"approve"] ? @"approve" : @"open";
  goNotificationAction((char *)r.notification.request.identifier.UTF8String, (char *)action.UTF8String);
  done();
}

// The app's notifications show while it is in front too.
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
       willPresentNotification:(UNNotification *)n
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
  done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionSound);
}
@end

static IncentruNotices *notices;
static int allowed = -1; // -1 not known yet, 0 refused, 1 allowed

// incentru_notify_init sets up notifications with buttons. It is 0 where they cannot be used,
// as for a program outside an app bundle.
int incentru_notify_init(const char *approve, const char *open) {
  if (NSBundle.mainBundle.bundleIdentifier == nil) return 0;
  UNUserNotificationCenter *center = UNUserNotificationCenter.currentNotificationCenter;
  notices = [[IncentruNotices alloc] init];
  center.delegate = notices;
  UNNotificationAction *a = [UNNotificationAction actionWithIdentifier:@"approve"
                                                                 title:[NSString stringWithUTF8String:approve]
                                                               options:UNNotificationActionOptionNone];
  UNNotificationAction *o = [UNNotificationAction actionWithIdentifier:@"open"
                                                                 title:[NSString stringWithUTF8String:open]
                                                               options:UNNotificationActionOptionForeground];
  UNNotificationCategory *change = [UNNotificationCategory categoryWithIdentifier:@"change"
                                                                          actions:@[ a, o ]
                                                                intentIdentifiers:@[]
                                                                          options:UNNotificationCategoryOptionNone];
  UNNotificationCategory *plain = [UNNotificationCategory categoryWithIdentifier:@"plain"
                                                                         actions:@[ o ]
                                                               intentIdentifiers:@[]
                                                                         options:UNNotificationCategoryOptionNone];
  [center setNotificationCategories:[NSSet setWithObjects:change, plain, nil]];
  [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
                        completionHandler:^(BOOL granted, NSError *error) {
                          allowed = granted && error == nil ? 1 : 0;
                        }];
  return 1;
}

// incentru_notify shows a notification; it is 0 where the system does not let the app, so
// the caller shows it another way.
int incentru_notify(const char *id, const char *title, const char *body, int approvable) {
  if (notices == nil || allowed == 0) return 0;
  UNMutableNotificationContent *c = [[UNMutableNotificationContent alloc] init];
  c.title = [NSString stringWithUTF8String:title];
  c.body = [NSString stringWithUTF8String:body];
  c.categoryIdentifier = approvable ? @"change" : @"plain";
  c.sound = UNNotificationSound.defaultSound;
  UNNotificationRequest *r = [UNNotificationRequest requestWithIdentifier:[NSString stringWithUTF8String:id]
                                                                  content:c
                                                                  trigger:nil];
  [UNUserNotificationCenter.currentNotificationCenter addNotificationRequest:r withCompletionHandler:nil];
  return 1;
}
