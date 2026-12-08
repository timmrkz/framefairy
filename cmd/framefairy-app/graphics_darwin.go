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

// readGraphics hands the app's machine what Metal recommends as the most
// this Mac's graphics side may use at once, in bytes, which is what macOS
// lets it wire down, see engine.Machine.ReadGraphicsWith. It is asked once,
// the first time a model is judged, since it changes only with a restart.
// A Mac where Metal finds no device gets GraphicsShare of its memory.
func readGraphics(m *engine.Machine) {
	m.ReadGraphicsWith(sync.OnceValue(func() int64 {
		if n := int64(C.graphicsMost()); n > 0 {
			return n
		}
		return engine.GraphicsShare(engine.MachineMemory())
	}))
}
