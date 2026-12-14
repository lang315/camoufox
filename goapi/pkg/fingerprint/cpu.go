package fingerprint

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/fpgen"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// CPU is the CPU an identity claims, as launch_options' cpu: an architecture
// ("x86" or "arm") and a manufacturer. A side left empty is open.
type CPU struct{ Arch, Manufacturer string }

var launcherOSes = []string{"windows", "macos", "linux"}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ResolveCPU is coherence.resolve_cpu: it fails for a CPU no real machine
// running targetOS has, and fills in the architecture a manufacturer implies.
func ResolveCPU(cpu CPU, targetOS string) (CPU, error) {
	if refusal := cpuRefusal(optional(cpu.Arch), optional(cpu.Manufacturer), targetOS); refusal != "" {
		return CPU{}, errors.New(refusal)
	}
	if cpu.Arch == "" && cpu.Manufacturer != "" {
		for _, a := range cpuArches {
			if slices.Contains(cpuManufacturers(targetOS, a), cpu.Manufacturer) {
				cpu.Arch = a
				break
			}
		}
	}
	return cpu, nil
}

// OSForCPU is utils.py _os_for_cpu: the OSes a machine with this CPU can run,
// among oses (every OS when empty). With no OS asked for, only OSes with a GPU
// fpgen recorded beside such a CPU are drawn. cores is the count the identity
// reports whatever it draws, or 0 when the drawn count stays: an x86 Mac is one
// of Intel's, so a count none of those has rules macOS out, with coresNote.
func OSForCPU(cpu CPU, oses []string, cores int, coresNote string) ([]string, error) {
	asked := launcherOSes
	if len(oses) > 0 {
		for _, name := range oses {
			if name != strings.ToLower(name) || !slices.Contains(launcherOSes, name) {
				return nil, errs.Tag(errs.InvalidOS, fmt.Errorf("Camoufox does not support the OS: %s", PyRepr(name)))
			}
		}
		asked = oses
	}
	var fits, reasons []string
	for _, name := range asked {
		resolved, err := ResolveCPU(cpu, name)
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		if name == "macos" && resolved.Arch == "x86" && cores != 0 && !slices.Contains(intelMacDgpuCores, float64(cores)) {
			reasons = append(reasons, fmt.Sprintf("no Intel Mac reports %d logical cores. %s", cores, coresNote))
			continue
		}
		if len(oses) == 0 {
			gpus, err := firefoxGPUs(osKey(name))
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(gpus, func(g gpuResult) bool {
				return gpuFitsCPU(g.renderer, name, resolved.Arch, resolved.Manufacturer)
			}) {
				reasons = append(reasons, fmt.Sprintf("fpgen has recorded no %s GPU beside that CPU", name))
				continue
			}
		}
		fits = append(fits, name)
	}
	if len(fits) == 0 {
		return nil, fmt.Errorf("cpu=%+v: %s", cpu, strings.Join(slices.Compact(reasons), "; "))
	}
	return fits, nil
}

// WriteCPU claims cpu for the identity, as launch_options does once the OS is
// known: the architecture a manufacturer implies filled in, a key set replaced.
func WriteCPU(cfg *config.Config, cpu CPU, targetOS string) error {
	resolved, err := ResolveCPU(cpu, targetOS)
	if err != nil {
		return fmt.Errorf("cpu=%+v: %w", cpu, err)
	}
	if resolved.Arch != "" {
		cfg.CPUArch = resolved.Arch
	}
	if resolved.Manufacturer != "" {
		cfg.CPUManufacturer = resolved.Manufacturer
	}
	return nil
}

// CheckCPU is coherence.cpu_conflict for a CPU the caller named: it fails when
// the identity's GPU or core count contradicts it. coresNote says where a
// contradicting core count came from.
func CheckCPU(cfg *config.Config, cpu CPU, targetOS, coresNote string) error {
	c, err := identityOf(cfg)
	if err != nil {
		return err
	}
	if conflict := cpuConflict(c, targetOS, coresNote); conflict != "" {
		return fmt.Errorf("cpu=%+v: %s", cpu, conflict)
	}
	return nil
}

// SetCPUDefault is fingerprints.py set_cpu_default: it fills in the CPU the
// identity claims, once its GPU and core count are final. The GPU decides what
// it can, then a core count only Intel ships; any other x86 identity's vendor is
// drawn at Firefox's own x86 split, seeded by the identity. Keys the config
// sets are kept.
func SetCPUDefault(cfg *config.Config, targetOS string, seed uint32) error {
	_, err := edit(cfg, func(c identity) []Violation {
		hwArch, maker := hardwareCPU(c, targetOS)
		arch, _ := c["cpu:arch"].(string)
		if _, set := c["cpu:arch"]; !set {
			if arch = hwArch; arch == "" {
				arch = "x86"
			}
			c["cpu:arch"] = arch
		}
		if _, set := c["cpu:manufacturer"]; set {
			return nil
		}
		if maker == "" && arch == "x86" {
			maker = "amd"
			if pyrandom.New(uint64(seed^0xC9D0)).Random() < launcher.X86IntelShare {
				maker = "intel"
			}
		}
		if maker != "" {
			c["cpu:manufacturer"] = maker
		}
		return nil
	})
	return err
}

// CPUIdentityPref is utils.py cpu_identity_pref: general.cpu_identity for the
// identity's CPU. 0 computes as the host; every ARM64 CPU computes alike.
func CPUIdentityPref(cfg *config.Config) int {
	if cfg.CPUArch == "arm" {
		return int(launcher.CPUIdentityPref["arm"])
	}
	if cfg.CPUArch == "x86" || cfg.CPUArch == "" {
		return int(launcher.CPUIdentityPref["x86/"+cfg.CPUManufacturer])
	}
	return 0
}

// VPXRealtimeOnly is utils.py vpx_realtime_only: Firefox builds libvpx
// realtime-only for Windows and Linux on ARM64, which changes the WebCodecs VP8
// and VP9 encoders' output.
func VPXRealtimeOnly(cfg *config.Config, targetOS string) bool {
	return cfg.CPUArch == "arm" && (osKey(targetOS) == "win" || osKey(targetOS) == "lin")
}

// CPUArchOfPref is utils.py launch_cpu_arch for a launch's general.cpu_identity:
// the architecture that pref computes as, or "" for 0 (the host's own).
func CPUArchOfPref(pref int) string {
	for key, value := range launcher.CPUIdentityPref {
		if pref != 0 && int(value) == pref {
			arch, _, _ := strings.Cut(key, "/")
			return arch
		}
	}
	return ""
}

// ClaimedCPUArch is fingerprints.py claimed_cpu_arch: the architecture the
// identity claims, its cpu:arch, else the one its GPU or core count implies, else x86.
func ClaimedCPUArch(cfg *config.Config, targetOS string) (string, error) {
	c, err := identityOf(cfg)
	if err != nil {
		return "", err
	}
	if arch, _ := c["cpu:arch"].(string); arch != "" {
		return arch, nil
	}
	if arch, _ := hardwareCPU(c, targetOS); arch != "" {
		return arch, nil
	}
	return "x86", nil
}

// DrawOSForCPU is webgl.py draw_os_for_cpu: an OS for an identity of this CPU
// architecture, drawn as fpgen weighs Firefox's OSes among those with a recorded
// hardware GPU that can stand beside it.
func DrawOSForCPU(rng *pyrandom.Random, arch string) (string, error) {
	var names []string
	for _, name := range launcherOSes {
		gpus, err := firefoxGPUs(osKey(name))
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(gpus, func(g gpuResult) bool {
			return !SoftwareRenderer(g.renderer) && gpuFitsCPU(g.renderer, name, arch, "")
		}) {
			names = append(names, fpgenOS[name])
		}
	}
	m, err := fpgen.Load()
	if err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	sample, err := m.Generate(rng, []fpgen.Condition{fpgen.Is("browser", "Firefox"), fpgen.Where("os", func(v any) bool {
		s, _ := v.(string)
		return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, s) })
	})}, "os")
	if err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	values, err := m.Fingerprint(sample)
	if err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	drawn, _ := values["os"].(string)
	return strings.ToLower(drawn), nil
}
