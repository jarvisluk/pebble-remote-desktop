//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#include <stddef.h>
#include <string.h>

static void copyErrMessage(NSString *msg, char *errBuf, size_t errBufLen) {
    if (errBuf == NULL || errBufLen == 0) {
        return;
    }
    errBuf[0] = '\0';
    if (msg == nil || msg.length == 0) {
        return;
    }
    const char *utf8 = [msg UTF8String];
    if (utf8 != NULL) {
        strlcpy(errBuf, utf8, errBufLen);
    }
}

// pebbleVerifyDeviceOwnerAuth prompts the macOS host owner via Touch ID, Apple Watch,
// or macOS login password using LAPolicyDeviceOwnerAuthentication.
// Returns:
//   0  = authenticated
//  -1  = authentication failed
//  -2  = authentication unavailable (fail-closed)
//  -3  = authentication cancelled or timed out
int pebbleVerifyDeviceOwnerAuth(const char *reasonUTF8, char *errBuf, size_t errBufLen) {
    @autoreleasepool {
        if (errBuf != NULL && errBufLen > 0) {
            errBuf[0] = '\0';
        }

        LAContext *ctx = [[LAContext alloc] init];
        NSError *canEvalErr = nil;
        if (![ctx canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:&canEvalErr]) {
            copyErrMessage(canEvalErr.localizedDescription ?: @"device owner authentication unavailable", errBuf, errBufLen);
            return -2;
        }

        NSString *reason = @"Authorize sensitive host operation";
        if (reasonUTF8 != NULL && reasonUTF8[0] != '\0') {
            NSString *decoded = [NSString stringWithUTF8String:reasonUTF8];
            if (decoded != nil && decoded.length > 0) {
                reason = decoded;
            }
        }

        __block int resultCode = -1;
        __block NSString *resultErr = nil;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);

        [ctx evaluatePolicy:LAPolicyDeviceOwnerAuthentication
            localizedReason:reason
                      reply:^(BOOL success, NSError * _Nullable evalErr) {
            if (success) {
                resultCode = 0;
            } else if (evalErr != nil &&
                       (evalErr.code == LAErrorUserCancel ||
                        evalErr.code == LAErrorSystemCancel ||
                        evalErr.code == LAErrorAppCancel)) {
                resultCode = -3;
                resultErr = evalErr.localizedDescription;
            } else {
                resultCode = -1;
                resultErr = evalErr.localizedDescription;
            }
            dispatch_semaphore_signal(sem);
        }];

        dispatch_time_t timeout = dispatch_time(DISPATCH_TIME_NOW, (int64_t)(60 * NSEC_PER_SEC));
        if (dispatch_semaphore_wait(sem, timeout) != 0) {
            [ctx invalidate];
            copyErrMessage(@"owner authentication timed out", errBuf, errBufLen);
            return -3;
        }

        if (resultCode != 0 && resultErr != nil) {
            copyErrMessage(resultErr, errBuf, errBufLen);
        }
        return resultCode;
    }
}
