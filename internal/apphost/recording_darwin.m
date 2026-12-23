//go:build darwin && cgo && !server

#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <stdint.h>

extern void dingRecordingAuthenticationResult(uintptr_t attempt, int success);
extern void dingRecordingScreenState(uintptr_t observer, int locked);

int dingRecordingAuthenticationAvailable(void) {
    @autoreleasepool {
        LAContext *context = [[LAContext alloc] init];
        BOOL available = [context canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:NULL];
        [context release];
        return available;
    }
}

void dingRecordingAuthenticate(const char *reason, uintptr_t attempt) {
    @autoreleasepool {
        NSString *message = [[NSString alloc] initWithUTF8String:reason];
        LAContext *context = [[LAContext alloc] init];
        [context evaluatePolicy:LAPolicyDeviceOwnerAuthentication localizedReason:message
            reply:^(BOOL success, NSError *error) {
                dingRecordingAuthenticationResult(attempt, success);
                [context release];
            }];
        [message release];
    }
}

@interface DingRecordingScreenObserver : NSObject
@property (assign) uintptr_t handle;
- (void)locked:(NSNotification *)event;
- (void)unlocked:(NSNotification *)event;
@end

@implementation DingRecordingScreenObserver
- (void)locked:(NSNotification *)event {
    @synchronized (self) {
        if (self.handle != 0) dingRecordingScreenState(self.handle, 1);
    }
}
- (void)unlocked:(NSNotification *)event {
    @synchronized (self) {
        if (self.handle != 0) dingRecordingScreenState(self.handle, 0);
    }
}
@end

void *dingRecordingObserveLock(uintptr_t handle, const char *lockName, const char *unlockName) {
    @autoreleasepool {
        DingRecordingScreenObserver *observer = [[DingRecordingScreenObserver alloc] init];
        observer.handle = handle;
        NSDistributedNotificationCenter *center = [NSDistributedNotificationCenter defaultCenter];
        [center addObserver:observer selector:@selector(locked:) name:[NSString stringWithUTF8String:lockName] object:nil
            suspensionBehavior:NSNotificationSuspensionBehaviorDeliverImmediately];
        [center addObserver:observer selector:@selector(unlocked:) name:[NSString stringWithUTF8String:unlockName] object:nil
            suspensionBehavior:NSNotificationSuspensionBehaviorDeliverImmediately];
        return observer;
    }
}

void dingRecordingStopObservingLock(void *value) {
    DingRecordingScreenObserver *observer = (DingRecordingScreenObserver *)value;
    @synchronized (observer) {
        observer.handle = 0;
    }
    [[NSDistributedNotificationCenter defaultCenter] removeObserver:observer];
    [observer release];
}
