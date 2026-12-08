package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Metal -framework Foundation

#import <Metal/Metal.h>
#include <stdint.h>

// What Metal recommends as the most the graphics side may use at once,
// recommendedMaxWorkingSetSize, or 0 where there is no device.
static uint64_t graphicsMost(void) {
	@autoreleasepool {
		id<MTLDevice> device = MTLCreateSystemDefaultDevice();
		if (device == nil) {
			return 0;
		}
		uint64_t n = (uint64_t)[device recommendedMaxWorkingSetSize];
		[device release];
		return n;
	}
}
*/
import "C"

import (
	"sync"

	"framefairy/engine"
)

// graphicsMemory is how much of this Mac's memory its graphics side may
// use, in bytes: what Metal recommends as the most to use at once, which
// is what macOS lets it wire down, or engine.GraphicsShare of the memory
// where Metal does not say. llama-server puts every layer there, so a
// model that needs more is too big, see engine.LanguageModel.FitsIn. It
// is asked once, since it changes only with a restart.
var graphicsMemory = sync.OnceValue(func() int64 {
	if n := int64(C.graphicsMost()); n > 0 {
		return n
	}
	return engine.GraphicsShare(engine.MachineMemory())
})
