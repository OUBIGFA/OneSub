package main

import (
	"fmt"
	"strconv"
	"sync"
	"time"
	"unsafe"

	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"golang.org/x/sys/windows"
)

var winMidi = windows.NewLazySystemDLL("winmm.dll")
var midiStreams sync.Map

type midiEvent struct {
	key      int
	velocity float64
	at       time.Time
}
type midiInput struct {
	handles []uintptr
	events  chan midiEvent
}

var midiCallback = windows.NewCallback(func(h, msg, instance, data, stamp uintptr) uintptr {
	if msg != 0x3c3 {
		return 0
	}
	if d, ok := midiStreams.Load(h); ok {
		kind := (data >> 4) & 15
		if kind == 8 || kind == 9 {
			vel := float64((data>>16)&127) / 127
			if kind == 8 {
				vel = 0
			}
			select {
			case d.(*midiInput).events <- midiEvent{int(data >> 8 & 127), vel, time.Now()}:
			default:
			}
		}
	}
	return 0
})

func midiDevices() []option {
	opts := []option{{"", l.SfxMidiScreen()}}
	count, _, _ := winMidi.NewProc("midiInGetNumDevs").Call()
	if count > 1 {
		opts = append(opts, option{"all", l.SfxMidiAll()})
	}
	for i := uintptr(0); i < count; i++ {
		var caps struct {
			MID, PID uint16
			Version  uint32
			Name     [32]uint16
			Support  uint32
		}
		code, _, _ := winMidi.NewProc("midiInGetDevCapsW").Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps))
		if code == 0 {
			opts = append(opts, option{strconv.Itoa(int(i)), windows.UTF16ToString(caps.Name[:])})
		}
	}
	return opts
}
func openMidiInput(id string) (*midiInput, error) {
	input := &midiInput{events: make(chan midiEvent, 1024)}
	for _, dev := range midiDevices() {
		index, err := strconv.Atoi(dev.ID)
		if err != nil || id != "all" && id != dev.ID {
			continue
		}
		var h uintptr
		code, _, _ := winMidi.NewProc("midiInOpen").Call(uintptr(unsafe.Pointer(&h)), uintptr(index), midiCallback, 0, 0x30000)
		if code == 0 {
			midiStreams.Store(h, input)
			input.handles = append(input.handles, h)
			code, _, _ = winMidi.NewProc("midiInStart").Call(h)
		}
		if code != 0 {
			input.close()
			return nil, fmt.Errorf("MIDI · %s (%d)", dev.Label, code)
		}
	}
	if len(input.handles) == 0 {
		return nil, fmt.Errorf("%s: %s", l.SfxMidiDevice(), id)
	}
	return input, nil
}
func (in *midiInput) close() {
	for _, h := range in.handles {
		winMidi.NewProc("midiInStop").Call(h)
		winMidi.NewProc("midiInReset").Call(h)
		winMidi.NewProc("midiInClose").Call(h)
		midiStreams.Delete(h)
	}
	close(in.events)
}
