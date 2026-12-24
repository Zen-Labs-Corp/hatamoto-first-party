package main

const (
	// guestMemoryPages is plugin.json limits.memory_pages (64 KiB pages);
	// manifest_test keeps them equal.
	guestMemoryPages = 384
	// guestMemoryLimit is the Go runtime's soft memory limit: 3/4 of the
	// guest's linear memory, so the GC runs before an allocation would need
	// more than the cap.
	guestMemoryLimit = guestMemoryPages * (64 << 10) * 3 / 4 // 18 MiB
)
