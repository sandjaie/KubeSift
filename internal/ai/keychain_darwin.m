//go:build darwin && cgo

/*
Purpose: Access one private generic password.
Used by: The native AI configuration service.
Responsibilities: Add, read or delete without synchronization.
Important: Never enumerate accounts.
*/
#import <Foundation/Foundation.h>
#import <Security/Security.h>
int aiItem(int action,const char *service,const char *account,void *bytes,int size,void **out,int *length) {
    @autoreleasepool {
        NSMutableDictionary *q = [NSMutableDictionary dictionaryWithDictionary:@{
            (id)kSecClass:(id)kSecClassGenericPassword,
            (id)kSecAttrService:[NSString stringWithUTF8String:service],
            (id)kSecAttrAccount:[NSString stringWithUTF8String:account],
            (id)kSecAttrSynchronizable:@NO
        }];
        OSStatus status;
        if (action == 1) {
            // The existing file-backed store can offer to reset the system
            // keychain on add. Check its default destination without writing.
            SecKeychainStatus flags = 0;
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
            status = SecKeychainGetStatus(NULL, &flags);
#pragma clang diagnostic pop
            if (status != errSecSuccess) return 2;
            if (!(flags & kSecUnlockStateStatus)) return 3;
            if (!(flags & kSecWritePermStatus)) return 2;
            q[(id)kSecValueData] = [NSData dataWithBytes:bytes length:size];
            status = SecItemAdd((CFDictionaryRef)q, NULL);
            if (status == errSecUserCanceled) return 4;
            if (status == errSecNoDefaultKeychain || status == errSecNoSuchKeychain) return 2;
        } else if (action == 2) {
            status = SecItemDelete((CFDictionaryRef)q);
        } else {
            q[(id)kSecReturnData] = @YES;
            q[(id)kSecMatchLimit] = (id)kSecMatchLimitOne;
            CFTypeRef result = NULL;
            status = SecItemCopyMatching((CFDictionaryRef)q,&result);
            if (status == errSecSuccess) {
                NSData *data = (NSData *)result;
                if (data.length && data.length <= 65536) {
                    *length = (int)data.length;
                    *out = malloc(data.length);
                    if (*out) memcpy(*out,data.bytes,data.length);
                }
                CFRelease(result);
                if (!*out) return -1;
            }
        }
        return status == errSecSuccess ? 0 : status == errSecItemNotFound ? 1 : -1;
    }
}
