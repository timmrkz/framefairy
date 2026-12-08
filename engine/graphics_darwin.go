package engine

/*
#cgo LDFLAGS: -framework Metal -framework Foundation
#include <stdint.h>

uint64_t ff_graphics_memory(void);
*/
import "C"

import "sync"

// systemGraphics is what Metal recommends as the most the graphics side
// of this Mac may use at once, or graphicsShare of its memory where Metal
// does not say. It is asked once, since it changes only with a restart.
var systemGraphics = sync.OnceValue(func() int64 {
	if n := int64(C.ff_graphics_memory()); n > 0 {
		return n
	}
	return graphicsShare(MachineMemory())
})
