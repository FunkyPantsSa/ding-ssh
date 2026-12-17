//go:build darwin && cgo && !server

#import <Cocoa/Cocoa.h>

static void dingConfigureGlass(NSVisualEffectView *glass, BOOL enabled) {
    glass.material = NSVisualEffectMaterialSidebar;
    glass.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    glass.state = enabled ? NSVisualEffectStateActive : NSVisualEffectStateInactive;
    glass.hidden = !enabled;
    glass.emphasized = NO;
}

// Called on the UI thread for application webview windows only.
void dingSetAppearance(void *nativeWindow, int tone, int glassEnabled) {
    NSWindow *window = (NSWindow *)nativeWindow;
    NSAppearance *appearance = nil;
    if (tone == 1) appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    if (tone == 2) {
        if (@available(macOS 10.14, *)) appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    }
    window.appearance = appearance;
    // Let AppKit animate ordering even for the frameless terminal windows.
    window.animationBehavior = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion
        ? NSWindowAnimationBehaviorNone : NSWindowAnimationBehaviorDocumentWindow;
    BOOL enabled = glassEnabled != 0;
    // The backdrop is a sibling below WKWebView. Leave any effects inside
    // WebKit's own view hierarchy untouched.
    BOOL found = NO;
    for (NSView *child in window.contentView.subviews) {
        if ([child isKindOfClass:NSVisualEffectView.class]) {
            dingConfigureGlass((NSVisualEffectView *)child, enabled);
            found = YES;
        }
    }
    if (enabled && !found) {
        NSVisualEffectView *glass = [[NSVisualEffectView alloc] initWithFrame:window.contentView.bounds];
        glass.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        [window.contentView addSubview:glass positioned:NSWindowBelow relativeTo:nil];
        dingConfigureGlass(glass, YES);
        [glass release];
    }
    window.opaque = !enabled;
    window.backgroundColor = enabled ? NSColor.clearColor : NSColor.windowBackgroundColor;
    [window.contentView setNeedsDisplay:YES];
}
