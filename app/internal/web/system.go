package web

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	info := map[string]any{
		"version":         s.Version,
		"previousVersion": s.Upd.PreviousVersion(),
		"exe":             s.Upd.Exe,
		"config":          s.Cfg.Path(),
		"arch":            runtime.GOOS + "/" + runtime.GOARCH,
		"goVersion":       runtime.Version(),
		"started":         s.Started.Format(time.RFC3339),
	}
	info["hostname"], _ = os.Hostname()
	if m := readTrim("/proc/device-tree/model"); m != "" {
		info["model"] = strings.TrimRight(m, "\x00")
	}
	if up := readTrim("/proc/uptime"); up != "" {
		if f, err := strconv.ParseFloat(strings.Fields(up)[0], 64); err == nil {
			info["systemUptime"] = f
		}
	}
	if la := readTrim("/proc/loadavg"); la != "" {
		info["load"] = strings.Join(strings.Fields(la)[:3], " ")
	}
	if t := readTrim("/sys/class/thermal/thermal_zone0/temp"); t != "" {
		if v, err := strconv.Atoi(t); err == nil {
			info["tempC"] = float64(v) / 1000
		}
	}
	if mi := readTrim("/proc/meminfo"); mi != "" {
		for _, l := range strings.Split(mi, "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && (f[0] == "MemTotal:" || f[0] == "MemAvailable:") {
				kb, _ := strconv.Atoi(f[1])
				info[strings.TrimSuffix(f[0], ":")+"MB"] = kb / 1024
			}
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs(s.Cfg.Path()[:strings.LastIndex(s.Cfg.Path(), "/")+1], &st) == nil {
		info["diskFreeMB"] = st.Bavail * uint64(st.Bsize) / (1 << 20)
	}
	// Pi power problems (under-voltage is the #1 cause of flaky Pis)
	if p, err := exec.LookPath("vcgencmd"); err == nil {
		if out, err := exec.Command(p, "get_throttled").Output(); err == nil {
			v := strings.TrimPrefix(strings.TrimSpace(string(out)), "throttled=")
			if n, err := strconv.ParseUint(strings.TrimPrefix(v, "0x"), 16, 32); err == nil {
				info["throttled"] = n
				var warn []string
				if n&0x1 != 0 {
					warn = append(warn, "under-voltage now")
				} else if n&0x10000 != 0 {
					warn = append(warn, "under-voltage since boot")
				}
				if n&0x4 != 0 {
					warn = append(warn, "throttled now")
				}
				info["powerWarnings"] = warn
			}
		}
	}
	var ips []string
	if ifs, err := net.Interfaces(); err == nil {
		for _, i := range ifs {
			if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 ||
				strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-") || strings.HasPrefix(i.Name, "veth") {
				continue
			}
			addrs, _ := i.Addrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
					ips = append(ips, i.Name+" "+n.IP.String())
				}
			}
		}
	}
	info["ips"] = ips
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	info["heapMB"] = ms.HeapAlloc / (1 << 20)
	writeJSON(w, info)
}
