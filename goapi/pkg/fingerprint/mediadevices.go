package fingerprint

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// pythonlib's catalogue of desktop media devices, kept byte-identical by
// data_drift_test.go.
//
//go:embed data/media-devices.json
var rawMediaDevices []byte

type mediaItem struct {
	W    float64  `json:"w"`
	Mics []string `json:"mics"`
	Outs []string `json:"outs"`
	Cam  string   `json:"cam"`
	Mic  string   `json:"mic"`
}

type mediaCatalog struct {
	Cards          []mediaItem `json:"cards"`
	Headsets       []mediaItem `json:"headsets"`
	Displays       []mediaItem `json:"displays"`
	Cameras        []mediaItem `json:"cameras"`
	PHeadset       float64     `json:"p_headset"`
	PDisplay       float64     `json:"p_display"`
	PExtraCamera   float64     `json:"p_extra_camera"`
	MonitorSources bool        `json:"monitor_sources"`
}

// The file's "_comment" key is not a catalogue, so the OSes are named.
var mediaCatalogs = func() map[string]mediaCatalog {
	f := mustParse[struct {
		Win mediaCatalog `json:"win"`
		Mac mediaCatalog `json:"mac"`
		Lin mediaCatalog `json:"lin"`
	}](rawMediaDevices)
	return map[string]mediaCatalog{"win": f.Win, "mac": f.Mac, "lin": f.Lin}
}()

// Share of machines with no microphone at all and with a built-in camera, per
// OS, as fingerprints.py _MEDIA_P_NO_MIC and _MEDIA_P_BUILTIN_CAM.
var (
	mediaPNoMic      = map[string]float64{"win": 0.08, "mac": 0.0, "lin": 0.20}
	mediaPBuiltinCam = map[string]float64{"win": 0.78, "mac": 0.0, "lin": 0.45}
)

// setMediaDevices is set_media_devices_defaults: the identity's devices, keyed
// by the OS its navigator.platform claims.
func setMediaDevices(cfg *config.Config, seed uint64) {
	key := "lin"
	switch {
	case strings.HasPrefix(cfg.NavigatorPlatform, "Win"):
		key = "win"
	case strings.HasPrefix(cfg.NavigatorPlatform, "Mac"):
		key = "mac"
	}
	drawMediaDevices(cfg, key, seed)
}

func mediaWeightedChoice(r *pyrandom.Random, items []mediaItem) mediaItem {
	total := 0.0
	for _, it := range items {
		total += it.W
	}
	x := r.Random() * total
	for _, it := range items {
		x -= it.W
		if x < 0 {
			return it
		}
	}
	return items[len(items)-1]
}

type mediaDevice struct{ label, group string }

// drawMediaDevices is draw_media_devices: one machine's sound card, built-in
// camera, headset, display audio and external webcam, in that draw order.
// Devices of one piece of hardware share a group, as their groupId does.
func drawMediaDevices(cfg *config.Config, osKey string, seed uint64) {
	r := pyrandom.New(seed)
	cat := mediaCatalogs[osKey]
	var mics, outs, cams []mediaDevice
	n := 0
	group := func() string {
		n++
		return "hw-" + strconv.Itoa(n)
	}
	add := func(it mediaItem, grp string) {
		for _, m := range it.Mics {
			mics = append(mics, mediaDevice{m, grp})
		}
		for _, o := range it.Outs {
			outs = append(outs, mediaDevice{o, grp})
		}
		if it.Cam != "" {
			cams = append(cams, mediaDevice{it.Cam, group()})
		}
	}

	card := mediaWeightedChoice(r, cat.Cards)
	noMic := r.Random() < mediaPNoMic[osKey]
	cardGroup := group()
	if noMic {
		card.Mics = nil
	}
	add(card, cardGroup)
	pCam := mediaPBuiltinCam[osKey]
	if noMic {
		pCam *= 0.3
	}
	if r.Random() < pCam {
		var builtin []mediaItem
		for _, c := range cat.Cameras {
			if c.Mic == "" {
				builtin = append(builtin, c)
			}
		}
		if len(builtin) > 0 {
			cams = append(cams, mediaDevice{mediaWeightedChoice(r, builtin).Cam, group()})
		}
	}
	if r.Random() < cat.PHeadset {
		add(mediaWeightedChoice(r, cat.Headsets), group())
	}
	if r.Random() < cat.PDisplay {
		add(mediaWeightedChoice(r, cat.Displays), group())
	}
	if r.Random() < cat.PExtraCamera {
		var external []mediaItem
		for _, c := range cat.Cameras {
			if c.Mic != "" {
				external = append(external, c)
			}
		}
		if len(external) == 0 {
			external = cat.Cameras
		}
		cam := mediaWeightedChoice(r, external)
		grp := group()
		cams = append(cams, mediaDevice{cam.Cam, grp})
		if cam.Mic != "" {
			mics = append(mics, mediaDevice{cam.Mic, grp})
		}
	}
	// PulseAudio exposes a monitor source per output as a capture device.
	if cat.MonitorSources {
		for _, o := range outs {
			mics = append(mics, mediaDevice{"Monitor of " + o.label, o.group})
		}
	}

	split := func(ds []mediaDevice) (labels, groups []string) {
		for _, d := range ds {
			labels = append(labels, d.label)
			groups = append(groups, d.group)
		}
		return labels, groups
	}
	cfg.MediaDevicesEnabled = config.Bool(true)
	cfg.MediaDevicesMicros = config.Uint32(uint32(len(mics)))
	cfg.MediaDevicesWebcams = config.Uint32(uint32(len(cams)))
	cfg.MediaDevicesSpeakers = config.Uint32(uint32(len(outs)))
	cfg.MediaDevicesMicrophoneLabels, cfg.MediaDevicesMicrophoneGroups = split(mics)
	cfg.MediaDevicesWebcamLabels, cfg.MediaDevicesWebcamGroups = split(cams)
	cfg.MediaDevicesSpeakerLabels, cfg.MediaDevicesSpeakerGroups = split(outs)
	// The named fields omit an empty list, which Python writes as []. Marshal
	// takes a key from Extra only when its named field is left out.
	for key, n := range map[string]int{"microphone": len(mics), "webcam": len(cams), "speaker": len(outs)} {
		if n > 0 {
			continue
		}
		if cfg.Extra == nil {
			cfg.Extra = map[string]any{}
		}
		cfg.Extra["mediaDevices:"+key+"Labels"] = []string{}
		cfg.Extra["mediaDevices:"+key+"Groups"] = []string{}
	}
}
