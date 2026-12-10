//go:build macappstore

// Purpose: Save and resolve read-only macOS security-scoped bookmarks.
// Used by: The Store build's native kubeconfig picker.
// Responsibilities: Hold active URLs while their sources are configured.
// Important: File contents never enter user defaults.
#import <Foundation/Foundation.h>

static NSMutableDictionary *activeURLs;

static NSString *sourceKey(const char *sourceID) {
    return [@"KubeSift.SourceGrant." stringByAppendingString:[NSString stringWithUTF8String:sourceID]];
}

int ksSourceGrant(const char *sourceID, const char *filePath, int save) {
    @autoreleasepool {
        NSString *key = sourceKey(sourceID);
        NSString *path = [NSString stringWithUTF8String:filePath];
        NSUserDefaults *defaults = NSUserDefaults.standardUserDefaults;
        NSURLBookmarkCreationOptions options = NSURLBookmarkCreationWithSecurityScope | NSURLBookmarkCreationSecurityScopeAllowOnlyReadAccess;
        NSData *bookmark = save ? [[NSURL fileURLWithPath:path] bookmarkDataWithOptions:options includingResourceValuesForKeys:nil relativeToURL:nil error:nil] : [defaults dataForKey:key];
        if (!bookmark) return 0;
        BOOL stale = NO;
        NSURL *url = [NSURL URLByResolvingBookmarkData:bookmark options:NSURLBookmarkResolutionWithSecurityScope | NSURLBookmarkResolutionWithoutUI relativeToURL:nil bookmarkDataIsStale:&stale error:nil];
        if (!url || ![url.path isEqualToString:path] || ![url startAccessingSecurityScopedResource]) return 0;
        if (stale) {
            bookmark = [url bookmarkDataWithOptions:options includingResourceValuesForKeys:nil relativeToURL:nil error:nil];
            if (!bookmark) {
                [url stopAccessingSecurityScopedResource];
                return 0;
            }
        }
        if (save || stale) [defaults setObject:bookmark forKey:key];
        if (!activeURLs) activeURLs = [[NSMutableDictionary alloc] init];
        [activeURLs[key] stopAccessingSecurityScopedResource];
        activeURLs[key] = url;
        return 1;
    }
}

void ksForgetSourceGrant(const char *sourceID) {
    @autoreleasepool {
        NSString *key = sourceKey(sourceID);
        [activeURLs[key] stopAccessingSecurityScopedResource];
        [activeURLs removeObjectForKey:key];
        [NSUserDefaults.standardUserDefaults removeObjectForKey:key];
    }
}
