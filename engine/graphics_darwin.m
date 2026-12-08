#import <Metal/Metal.h>
#include <stdint.h>

// What Metal recommends as the most the graphics side may use at once,
// recommendedMaxWorkingSetSize, or 0 where there is no device.
uint64_t ff_graphics_memory(void) {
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
