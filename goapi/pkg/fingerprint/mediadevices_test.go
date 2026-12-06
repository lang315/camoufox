package fingerprint

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// The expected devices are pythonlib's, printed by:
//
//	json.dumps(draw_media_devices(os_key, seed), ensure_ascii=False)
func TestMediaDevicesMatchPython(t *testing.T) {
	for _, c := range []struct {
		os   string
		seed uint64
		want string
	}{
		{"win", 3106914158, `{"mediaDevices:enabled": true, "mediaDevices:micros": 1, "mediaDevices:webcams": 1, "mediaDevices:speakers": 1, "mediaDevices:microphoneLabels": ["Microphone Array (Intel® Smart Sound Technology for Digital Microphones)"], "mediaDevices:microphoneGroups": ["hw-1"], "mediaDevices:webcamLabels": ["Integrated Webcam"], "mediaDevices:webcamGroups": ["hw-2"], "mediaDevices:speakerLabels": ["Speaker (Realtek(R) Audio)"], "mediaDevices:speakerGroups": ["hw-1"]}`},
		{"win", 2, `{"mediaDevices:enabled": true, "mediaDevices:micros": 1, "mediaDevices:webcams": 1, "mediaDevices:speakers": 1, "mediaDevices:microphoneLabels": ["Microphone (Synaptics Audio)"], "mediaDevices:microphoneGroups": ["hw-1"], "mediaDevices:webcamLabels": ["Integrated Camera"], "mediaDevices:webcamGroups": ["hw-2"], "mediaDevices:speakerLabels": ["Speakers (Synaptics Audio)"], "mediaDevices:speakerGroups": ["hw-1"]}`},
		{"mac", 1, `{"mediaDevices:enabled": true, "mediaDevices:micros": 2, "mediaDevices:webcams": 1, "mediaDevices:speakers": 2, "mediaDevices:microphoneLabels": ["MacBook Pro Microphone", "AirPods Max"], "mediaDevices:microphoneGroups": ["hw-1", "hw-3"], "mediaDevices:webcamLabels": ["FaceTime HD Camera"], "mediaDevices:webcamGroups": ["hw-2"], "mediaDevices:speakerLabels": ["MacBook Pro Speakers", "AirPods Max"], "mediaDevices:speakerGroups": ["hw-1", "hw-3"]}`},
		// No camera: the empty lists are still written, as Python writes them.
		{"lin", 3106914158, `{"mediaDevices:enabled": true, "mediaDevices:micros": 2, "mediaDevices:webcams": 0, "mediaDevices:speakers": 1, "mediaDevices:microphoneLabels": ["Family 17h/19h HD Audio Controller Analog Stereo", "Monitor of Family 17h/19h HD Audio Controller Analog Stereo"], "mediaDevices:microphoneGroups": ["hw-1", "hw-1"], "mediaDevices:webcamLabels": [], "mediaDevices:webcamGroups": [], "mediaDevices:speakerLabels": ["Family 17h/19h HD Audio Controller Analog Stereo"], "mediaDevices:speakerGroups": ["hw-1"]}`},
		{"lin", 676456849, `{"mediaDevices:enabled": true, "mediaDevices:micros": 2, "mediaDevices:webcams": 1, "mediaDevices:speakers": 1, "mediaDevices:microphoneLabels": ["Tiger Lake-LP Smart Sound Technology Audio Controller Analog Stereo", "Monitor of Tiger Lake-LP Smart Sound Technology Audio Controller Analog Stereo"], "mediaDevices:microphoneGroups": ["hw-1", "hw-1"], "mediaDevices:webcamLabels": ["Chicony USB2.0 Camera: Chicony  (04f2:b6ea)"], "mediaDevices:webcamGroups": ["hw-2"], "mediaDevices:speakerLabels": ["Tiger Lake-LP Smart Sound Technology Audio Controller Analog Stereo"], "mediaDevices:speakerGroups": ["hw-1"]}`},
	} {
		var cfg config.Config
		drawMediaDevices(&cfg, c.os, c.seed)
		raw, err := cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var got, want map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(c.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s seed %d:\n got %s\nwant %s", c.os, c.seed, raw, c.want)
		}
	}
}

func TestACallersMediaDevicesAreKept(t *testing.T) {
	cfg := &config.Config{MediaDevicesWebcams: config.Uint32(3)}
	if err := Generate(cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if *cfg.MediaDevicesWebcams != 3 || cfg.MediaDevicesEnabled != nil || cfg.MediaDevicesMicrophoneLabels != nil {
		t.Errorf("a caller's mediaDevices: key was drawn over: webcams %d, enabled %v, mics %v",
			*cfg.MediaDevicesWebcams, cfg.MediaDevicesEnabled, cfg.MediaDevicesMicrophoneLabels)
	}
}

func TestAnIdentityHasMediaDevices(t *testing.T) {
	var cfg config.Config
	if err := Generate(&cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if cfg.MediaDevicesEnabled == nil || cfg.MediaDevicesSpeakers == nil || *cfg.MediaDevicesSpeakers == 0 {
		t.Errorf("the identity has no media devices: enabled %v, speakers %v", cfg.MediaDevicesEnabled, cfg.MediaDevicesSpeakers)
	}
}
