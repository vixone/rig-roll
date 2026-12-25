package platform

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// FreeMemory is how much memory programs can still get, in bytes. It says
// false where that cannot be read.
func FreeMemory() (int64, bool) {
	switch runtime.GOOS {
	case "linux":
		return linuxFree(func(name string) string {
			b, _ := os.ReadFile(name)
			return string(b)
		})
	case "darwin":
		// The unused memory alone is nearly always small on a Mac.
		out, err := exec.Command("vm_stat").Output()
		if err != nil {
			return 0, false
		}
		return vmStatFree(string(out))
	}
	return 0, false
}

// linuxFree is the computer's MemAvailable, or less where the container
// rig-roll runs in has a limit of its own (cgroup v2, then v1). The pages
// of files a container keeps can be given up, so they count as free.
func linuxFree(read func(string) string) (int64, bool) {
	free, ok := int64(0), false
	if kb, found := field(read("/proc/meminfo"), "MemAvailable:"); found {
		free, ok = kb*1024, true
	}
	for _, c := range [][4]string{
		{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.current", "/sys/fs/cgroup/memory.stat", "inactive_file"},
		{"/sys/fs/cgroup/memory/memory.limit_in_bytes", "/sys/fs/cgroup/memory/memory.usage_in_bytes", "/sys/fs/cgroup/memory/memory.stat", "total_inactive_file"},
	} {
		limit, err := strconv.ParseInt(strings.TrimSpace(read(c[0])), 10, 64)
		used, err2 := strconv.ParseInt(strings.TrimSpace(read(c[1])), 10, 64)
		if err != nil || err2 != nil {
			continue // no limit is written "max"
		}
		idle, _ := field(read(c[2]), c[3])
		if left := max(limit-used+idle, 0); !ok || left < free {
			free, ok = left, true
		}
	}
	return free, ok
}

// vmStatFree adds the pages vm_stat names as free for programs to get.
func vmStatFree(out string) (int64, bool) {
	_, size, ok := strings.Cut(out, "page size of ")
	if !ok {
		return 0, false
	}
	size, _, _ = strings.Cut(size, " ")
	page, err := strconv.ParseInt(size, 10, 64)
	if err != nil {
		return 0, false
	}
	pages := int64(0)
	for _, name := range []string{"Pages free:", "Pages inactive:", "Pages speculative:", "Pages purgeable:"} {
		n, found := field(out, name)
		if !found && name == "Pages free:" {
			return 0, false
		}
		pages += n
	}
	return pages * page, true
}

// field is the number after name at the start of a line.
func field(text, name string) (int64, bool) {
	for _, line := range strings.Split(text, "\n") {
		rest, ok := strings.CutPrefix(line, name)
		if !ok || rest != "" && rest[0] != ' ' {
			continue
		}
		words := strings.Fields(rest)
		if len(words) == 0 {
			break
		}
		n, err := strconv.ParseInt(strings.TrimSuffix(words[0], "."), 10, 64)
		return n, err == nil
	}
	return 0, false
}
