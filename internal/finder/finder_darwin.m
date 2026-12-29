//go:build darwin && cgo

#import <Foundation/Foundation.h>

long txt_compare_document_count(void) {
    NSAppleEventDescriptor *event = NSAppleEventManager.sharedAppleEventManager.currentAppleEvent;
    if (event.eventClass != kCoreEventClass || event.eventID != kAEOpenDocuments) {
        return 0;
    }
    return [event paramDescriptorForKeyword:keyDirectObject].numberOfItems;
}
