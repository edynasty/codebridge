#include <ApplicationServices/ApplicationServices.h>
#include <stdio.h>
#include <stdlib.h>

// Acceptance metadata only: no image capture, AX, titles, or permission requests.
int main(int argc, char **argv) {
    if (argc != 2) return 2;
    pid_t pid = (pid_t)strtol(argv[1], NULL, 10);
    CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
    if (!windows) return 3;
    int count = 0;
    for (CFIndex i = 0; i < CFArrayGetCount(windows); i++) {
        CFDictionaryRef window = CFArrayGetValueAtIndex(windows, i);
        int owner = 0, layer = -1;
        CFNumberRef ownerValue = CFDictionaryGetValue(window, kCGWindowOwnerPID);
        CFNumberRef layerValue = CFDictionaryGetValue(window, kCGWindowLayer);
        CFBooleanRef onScreen = CFDictionaryGetValue(window, kCGWindowIsOnscreen);
        CFDictionaryRef boundsValue = CFDictionaryGetValue(window, kCGWindowBounds);
        CGRect bounds;
        if (!ownerValue || !layerValue || !onScreen || !boundsValue) { CFRelease(windows); return 4; }
        if (!CFNumberGetValue(ownerValue, kCFNumberIntType, &owner) || !CFNumberGetValue(layerValue, kCFNumberIntType, &layer) || !CGRectMakeWithDictionaryRepresentation(boundsValue, &bounds)) { CFRelease(windows); return 4; }
        if (owner == pid && layer == 0 && CFBooleanGetValue(onScreen) && bounds.size.width > 0 && bounds.size.height > 0) count++;
    }
    CFRelease(windows);
    printf("%d\n", count);
    return 0;
}
