package camoufox

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ProcessCores is the cores the process pid may run on, in order.
func ProcessCores(pid int) ([]int, error) {
	var set unix.CPUSet
	if err := unix.SchedGetaffinity(pid, &set); err != nil {
		return nil, err
	}
	return coresOf(&set), nil
}

// ThreadCores is the cores of every thread of this process.
func ThreadCores() ([][]int, error) {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil, err
	}
	var out [][]int
	for _, task := range tasks {
		tid, err := strconv.Atoi(task.Name())
		if err != nil {
			return nil, err
		}
		cores, err := ProcessCores(tid)
		if err == unix.ESRCH { // the thread exited since the listing
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, cores)
	}
	return out, nil
}

// BrowserPID is the process Launch started for b.
func BrowserPID(b *Browser) int { return b.proc.(cmdProc).cmd.Process.Pid }

// Descendants is every process below pid.
func Descendants(pid int) ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	parents := map[int]int{}
	for _, e := range entries {
		child, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // exited since the listing
		}
		// "pid (name) state ppid ...", where name may hold spaces and parentheses.
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if parents[child], err = strconv.Atoi(fields[1]); err != nil {
			return nil, err
		}
	}
	return below(pid, parents), nil
}

// ManagedDisplay is the pid and number of the Xvfb Launch started for b.
func ManagedDisplay(b *Browser) (pid, number int) {
	d := b.display.(*virtualDisplay)
	return d.cmd.Process.Pid, d.number
}
