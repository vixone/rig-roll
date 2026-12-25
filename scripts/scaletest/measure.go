package main

// What the computer, or the container, has and what the script's processes
// use of it. Linux is read from /proc and the cgroup files, macOS from ps,
// sysctl, vm_stat and top.

import (
	"bufio"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type proc struct {
	pid, ppid, pgid int
	zombie          bool
	rss             uint64
	cpu, kids       float64 // seconds; kids are its ended children's (Linux)
	start           string  // tells a process from a later one with its id
}

// USER_HZ, the unit of /proc times: 100 on every Linux rig-roll builds for.
const ticks = 100

func parseStat(line string) (proc, bool) {
	// The name, in brackets, may hold spaces and brackets.
	i, j := strings.Index(line, " ("), strings.LastIndex(line, ") ")
	if i < 0 || j < 0 {
		return proc{}, false
	}
	f := strings.Fields(line[j+2:]) // f[0] is field 3, the state
	if len(f) < 22 {
		return proc{}, false
	}
	num := func(i int) float64 { v, _ := strconv.ParseFloat(f[i-3], 64); return v }
	pid, err := strconv.Atoi(line[:i])
	return proc{pid: pid, ppid: int(num(4)), pgid: int(num(5)), zombie: f[0] == "Z", rss: uint64(num(24)) * uint64(os.Getpagesize()),
		cpu: (num(14) + num(15)) / ticks, kids: (num(16) + num(17)) / ticks, start: f[22-3]}, err == nil
}

// parsePS reads ps -o pid=,ppid=,pgid=,state=,rss=,time=,lstart=.
func parsePS(out string) map[int]proc {
	ps := map[int]proc{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 7 {
			continue
		}
		n := func(i int) int { v, _ := strconv.Atoi(f[i]); return v }
		cpu := 0.0
		for _, part := range strings.Split(f[5], ":") {
			v, _ := strconv.ParseFloat(part, 64)
			cpu = cpu*60 + v
		}
		ps[n(0)] = proc{pid: n(0), ppid: n(1), pgid: n(2), zombie: strings.HasPrefix(f[3], "Z"), rss: uint64(n(4)) << 10, cpu: cpu, start: strings.Join(f[6:], " ")}
	}
	return ps
}

func processes() (map[int]proc, error) {
	if runtime.GOOS != "linux" {
		cmd := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,state=,rss=,time=,lstart=")
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		return parsePS(string(out)), err
	}
	dir, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	ps := map[int]proc{}
	for _, e := range dir {
		if b, err := os.ReadFile("/proc/" + e.Name() + "/stat"); err == nil {
			if p, ok := parseStat(string(b)); ok {
				ps[p.pid] = p
			}
		}
	}
	return ps, nil
}

// memoryOf is what a process takes: on Linux its share of the pages it uses
// (Pss), else its resident size, which counts shared pages for each.
func memoryOf(p proc) uint64 {
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/proc/" + strconv.Itoa(p.pid) + "/smaps_rollup"); err == nil {
			if v, ok := field(string(b), "Pss:"); ok {
				return v << 10
			}
		}
	}
	return p.rss
}

// marked are the processes whose environment holds mark: all that the script
// started, also one that left its parent and its group.
func marked(mark string) []int {
	var pids []int
	if runtime.GOOS != "linux" {
		out, _ := exec.Command("ps", "-A", "-Eww", "-o", "pid=,state=,command=").Output()
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) > 2 && !strings.HasPrefix(f[1], "Z") && strings.Contains(l, markName+"="+mark) {
				if pid, _ := strconv.Atoi(f[0]); pid != os.Getpid() {
					pids = append(pids, pid)
				}
			}
		}
		return pids
	}
	dir, _ := os.ReadDir("/proc")
	for _, e := range dir {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		if b, err := os.ReadFile("/proc/" + e.Name() + "/environ"); err == nil && strings.Contains(string(b), markName+"="+mark) {
			pids = append(pids, pid)
		}
	}
	return pids
}

const markName = "SCALETEST_MARK"

type memory struct {
	total, available uint64
	cgroup           bool // a container's or a group's limit, not the computer's
}

// field is the number after name at the start of a line.
func field(text, name string) (uint64, bool) {
	for _, l := range strings.Split(text, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == name {
			v, err := strconv.ParseUint(f[1], 10, 64)
			return v, err == nil
		}
	}
	return 0, false
}

func readFile(fsys fs.FS, name string) string {
	b, _ := fs.ReadFile(fsys, name)
	return strings.TrimSpace(string(b))
}

// cgroups are the folders whose limits hold this process: its own group and
// every one above it, for the unified tree ("") or a v1 controller.
func cgroups(fsys fs.FS, controller string) []string {
	own := "/"
	for _, l := range strings.Split(readFile(fsys, "proc/self/cgroup"), "\n") {
		f := strings.SplitN(l, ":", 3)
		if len(f) == 3 && (controller == "" && f[0] == "0" || controller != "" && strings.Contains(","+f[1]+",", ","+controller+",")) {
			own = f[2]
		}
	}
	root := path.Join("sys/fs/cgroup", controller)
	var dirs []string
	for p := path.Clean("/" + own); ; p = path.Dir(p) {
		dirs = append(dirs, path.Join(root, p))
		if p == "/" {
			return dirs
		}
	}
}

// linuxLimits is the smaller of the computer's memory and processors and
// those of the groups this process is in (cgroup v2 and v1).
func linuxLimits(fsys fs.FS, ncpu int) (memory, float64) {
	info := readFile(fsys, "proc/meminfo")
	total, _ := field(info, "MemTotal:")
	avail, _ := field(info, "MemAvailable:")
	m, cpus := memory{total: total << 10, available: avail << 10}, float64(ncpu)

	group := func(dir, limit, used, inactive string) {
		max, err := strconv.ParseUint(readFile(fsys, path.Join(dir, limit)), 10, 64)
		if err != nil || max >= total<<10 {
			return // "max", no file, or no limit below the computer's
		}
		now, _ := strconv.ParseUint(readFile(fsys, path.Join(dir, used)), 10, 64)
		cache, _ := field(readFile(fsys, path.Join(dir, "memory.stat")), inactive)
		now -= min(now, cache)
		m.total, m.cgroup = min(m.total, max), true
		m.available = min(m.available, max-min(max, now))
	}
	quota := func(q, period string) {
		a, e1 := strconv.ParseFloat(q, 64)
		b, e2 := strconv.ParseFloat(period, 64)
		if e1 == nil && e2 == nil && a > 0 && b > 0 {
			cpus = math.Min(cpus, a/b)
		}
	}
	for _, d := range cgroups(fsys, "") {
		group(d, "memory.max", "memory.current", "inactive_file")
		if f := strings.Fields(readFile(fsys, d+"/cpu.max")); len(f) == 2 {
			quota(f[0], f[1])
		}
	}
	for _, d := range cgroups(fsys, "memory") {
		group(d, "memory.limit_in_bytes", "memory.usage_in_bytes", "total_inactive_file")
	}
	for _, d := range cgroups(fsys, "cpu") {
		quota(readFile(fsys, d+"/cpu.cfs_quota_us"), readFile(fsys, d+"/cpu.cfs_period_us"))
	}
	return m, cpus
}

// machineCPU is the processor seconds the computer or the container has
// used since it started (Linux).
func machineCPU() float64 {
	root := os.DirFS("/")
	if v, ok := field(readFile(root, "sys/fs/cgroup/cpu.stat"), "usage_usec"); ok {
		return float64(v) / 1e6
	}
	if v, err := strconv.ParseFloat(readFile(root, "sys/fs/cgroup/cpuacct/cpuacct.usage"), 64); err == nil {
		return v / 1e9
	}
	f := strings.Fields(strings.SplitN(readFile(root, "proc/stat"), "\n", 2)[0])
	sum := 0.0
	for i, s := range f {
		// user, nice, system, irq, softirq, steal; not idle or iowait
		if v, _ := strconv.ParseFloat(s, 64); i == 1 || i == 2 || i == 3 || i == 6 || i == 7 || i == 8 {
			sum += v
		}
	}
	return sum / ticks
}

func parseVMStat(out string) uint64 {
	page := uint64(4096)
	if _, after, ok := strings.Cut(out, "page size of "); ok {
		if v, err := strconv.ParseUint(strings.Fields(after)[0], 10, 64); err == nil {
			page = v
		}
	}
	pages := uint64(0)
	for _, l := range strings.Split(out, "\n") {
		name, v, _ := strings.Cut(l, ":")
		if name == "Pages free" || name == "Pages inactive" || name == "Pages speculative" {
			n, _ := strconv.ParseUint(strings.Trim(v, " ."), 10, 64)
			pages += n
		}
	}
	return pages * page
}

func output(name string, args ...string) string {
	out, _ := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(out))
}

// A variable, so that the test can make memory run short at a chosen moment.
var readMemory = func() (memory, error) {
	if runtime.GOOS == "linux" {
		m, _ := linuxLimits(os.DirFS("/"), runtime.NumCPU())
		if m.total == 0 {
			return m, errors.New("cannot read /proc/meminfo")
		}
		return m, nil
	}
	total, err := strconv.ParseUint(output("sysctl", "-n", "hw.memsize"), 10, 64)
	m := memory{total: total, available: parseVMStat(output("vm_stat"))}
	if err != nil || m.available == 0 {
		return m, errors.New("cannot read this computer's memory: rig-roll's scale script runs on macOS and Linux")
	}
	return m, nil
}

func processors() float64 {
	if runtime.GOOS == "linux" {
		_, cpus := linuxLimits(os.DirFS("/"), runtime.NumCPU())
		return cpus
	}
	return float64(runtime.NumCPU())
}

// pressed says macOS itself warns that memory is short.
func pressed() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	level, _ := strconv.Atoi(output("sysctl", "-n", "kern.memorystatus_vm_pressure_level"))
	return level >= 2 // 1 normal, 2 warning, 4 critical
}

// watchTop keeps the processors busy now, on macOS: top prints them every
// second. Its first figure is not to be trusted. stop ends top and waits for
// it, so that it never outlives the script.
func watchTop(busy *atomic.Uint64) (stop func()) {
	if runtime.GOOS != "darwin" {
		return func() {}
	}
	cmd := exec.Command("top", "-l", "0", "-s", "1", "-n", "0")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return func() {}
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		seen := 0
		for sc := bufio.NewScanner(out); sc.Scan(); {
			l := sc.Text()
			f := strings.Fields(l)
			if !strings.HasPrefix(l, "CPU usage:") || len(f) < 7 {
				continue
			}
			if idle, err := strconv.ParseFloat(strings.TrimSuffix(f[6], "%"), 64); err == nil && seen > 0 {
				busy.Store(math.Float64bits((100 - idle) / 100 * float64(runtime.NumCPU())))
			}
			seen++
		}
	}()
	return sync.OnceFunc(func() {
		cmd.Process.Kill()
		<-read
		cmd.Wait()
	})
}
