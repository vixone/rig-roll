package platform

import (
	"runtime"
	"testing"
)

func TestFreeMemoryOnLinuxAndInAContainer(t *testing.T) {
	host := map[string]string{"/proc/meminfo": "MemTotal:       8000000 kB\nMemFree:          100000 kB\nMemAvailable:    2000000 kB\n"}
	read := func(files map[string]string) (int64, bool) {
		return linuxFree(func(n string) string { return files[n] })
	}
	if n, ok := read(host); !ok || n != 2000000*1024 {
		t.Fatal(n, ok)
	}
	host["/sys/fs/cgroup/memory.max"] = "max\n"
	host["/sys/fs/cgroup/memory.current"] = "5\n"
	if n, _ := read(host); n != 2000000*1024 {
		t.Fatal("no limit:", n)
	}
	host["/sys/fs/cgroup/memory.max"] = "1000000\n"
	host["/sys/fs/cgroup/memory.current"] = "900000\n"
	host["/sys/fs/cgroup/memory.stat"] = "anon 1\ninactive_file 50000\n"
	if n, ok := read(host); !ok || n != 150000 {
		t.Fatal("container:", n, ok)
	}
	if _, ok := read(nil); ok {
		t.Fatal("nothing to read is not known")
	}
}

func TestFreeMemoryOnAMac(t *testing.T) {
	out := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free:                                3.\nPages active:                            900.\nPages inactive:                           20.\nPages speculative:                         1.\nPages purgeable:                           2.\n"
	if n, ok := vmStatFree(out); !ok || n != 26*16384 {
		t.Fatal(n, ok)
	}
	if _, ok := vmStatFree("nonsense"); ok {
		t.Fatal("nonsense is not known")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if n, ok := FreeMemory(); !ok || n <= 0 {
			t.Fatal("this computer:", n, ok)
		}
	}
}
