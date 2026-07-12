//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/gen2brain/malgo"
)

type windowsAudioEngine struct {
	mu             sync.Mutex
	context        *malgo.AllocatedContext
	capture        []*malgo.Device
	player         *malgo.Device
	playbackQueue  *byteQueue
	volume         float64
	muted          bool
	mixerStop      chan struct{}
	processCapture *processLoopbackCapture
}

func newAudioEngine() (AudioEngine, error) {
	ctx, err := malgo.InitContext([]malgo.Backend{malgo.BackendWasapi}, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("initialize WASAPI: %w", err)
	}
	engine := &windowsAudioEngine{
		context:       ctx,
		playbackQueue: newByteQueue(24_000 * 2 * 4),
		volume:        1,
	}
	if err := engine.startPlayer(); err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		return nil, err
	}
	return engine, nil
}

func (e *windowsAudioEngine) startPlayer() error {
	config := malgo.DefaultDeviceConfig(malgo.Playback)
	config.Playback.Format = malgo.FormatS16
	config.Playback.Channels = 1
	config.SampleRate = 24_000
	config.PeriodSizeInMilliseconds = 20
	callbacks := malgo.DeviceCallbacks{Data: func(output, _ []byte, _ uint32) {
		for i := range output {
			output[i] = 0
		}
		e.playbackQueue.Read(output)
		e.mu.Lock()
		volume, muted := e.volume, e.muted
		e.mu.Unlock()
		if muted {
			volume = 0
		}
		if volume >= 0.999 {
			return
		}
		for i := 0; i+1 < len(output); i += 2 {
			sample := int16(binary.LittleEndian.Uint16(output[i:]))
			scaled := int16(float64(sample) * volume)
			binary.LittleEndian.PutUint16(output[i:], uint16(scaled))
		}
	}}
	device, err := malgo.InitDevice(e.context.Context, config, callbacks)
	if err != nil {
		return fmt.Errorf("initialize audio playback: %w", err)
	}
	if err := device.Start(); err != nil {
		device.Uninit()
		return fmt.Errorf("start audio playback: %w", err)
	}
	e.player = device
	return nil
}

func (e *windowsAudioEngine) Start(source string, suppressOwnPlayback bool, sink func([]byte), level func(float64)) error {
	e.Stop()
	switch source {
	case "screen":
		chunker := newPCMChunker(func(chunk []byte) {
			level(pcmLevel(chunk))
			sink(chunk)
		})
		return e.startScreenCapture(suppressOwnPlayback, chunker.Append)
	case "microphone":
		chunker := newPCMChunker(func(chunk []byte) {
			level(pcmLevel(chunk))
			sink(chunk)
		})
		return e.startCapture(malgo.Capture, chunker.Append)
	case "both":
		return e.startMixedCapture(suppressOwnPlayback, sink, level)
	default:
		return fmt.Errorf("unsupported audio source %q", source)
	}
}

func (e *windowsAudioEngine) startScreenCapture(excludeOwnPlayback bool, sink func([]byte)) error {
	if !excludeOwnPlayback {
		return e.startCapture(malgo.Loopback, sink)
	}
	capture, err := startProcessLoopbackCapture(sink)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.processCapture = capture
	e.mu.Unlock()
	return nil
}

func (e *windowsAudioEngine) startCapture(deviceType malgo.DeviceType, sink func([]byte)) error {
	config := malgo.DefaultDeviceConfig(deviceType)
	config.Capture.Format = malgo.FormatS16
	config.Capture.Channels = 1
	config.SampleRate = 16_000
	config.PeriodSizeInMilliseconds = 20
	callbacks := malgo.DeviceCallbacks{Data: func(_, input []byte, _ uint32) {
		if len(input) > 0 {
			sink(append([]byte(nil), input...))
		}
	}}
	device, err := malgo.InitDevice(e.context.Context, config, callbacks)
	if err != nil {
		return fmt.Errorf("initialize %s capture: %w", audioDeviceName(deviceType), err)
	}
	if err := device.Start(); err != nil {
		device.Uninit()
		return fmt.Errorf("start %s capture: %w", audioDeviceName(deviceType), err)
	}
	e.mu.Lock()
	e.capture = append(e.capture, device)
	e.mu.Unlock()
	return nil
}

func (e *windowsAudioEngine) startMixedCapture(suppressOwnPlayback bool, sink func([]byte), level func(float64)) error {
	screenQueue := newByteQueue(audioChunkBytes * 8)
	micQueue := newByteQueue(audioChunkBytes * 8)
	if err := e.startScreenCapture(suppressOwnPlayback, screenQueue.Write); err != nil {
		return err
	}
	if err := e.startCapture(malgo.Capture, micQueue.Write); err != nil {
		e.Stop()
		return err
	}
	stop := make(chan struct{})
	e.mu.Lock()
	e.mixerStop = stop
	e.mu.Unlock()
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		left := make([]byte, audioChunkBytes)
		right := make([]byte, audioChunkBytes)
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				clear(left)
				clear(right)
				leftN := screenQueue.Read(left)
				rightN := micQueue.Read(right)
				mixed := mixPCM16(left, right, leftN, rightN)
				level(pcmLevel(mixed))
				sink(mixed)
			}
		}
	}()
	return nil
}

func (e *windowsAudioEngine) Stop() {
	e.mu.Lock()
	devices := e.capture
	e.capture = nil
	stop := e.mixerStop
	e.mixerStop = nil
	processCapture := e.processCapture
	e.processCapture = nil
	e.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if processCapture != nil {
		processCapture.Stop()
	}
	for _, device := range devices {
		device.Uninit()
	}
	e.playbackQueue.Reset()
}

func (e *windowsAudioEngine) PlayPCM16(data []byte) {
	e.playbackQueue.Write(data)
}

func (e *windowsAudioEngine) SetVolume(volume float64, muted bool) {
	e.mu.Lock()
	e.volume = clamp(volume, 0, 1)
	e.muted = muted
	e.mu.Unlock()
}

func (e *windowsAudioEngine) Close() {
	e.Stop()
	if e.player != nil {
		e.player.Uninit()
		e.player = nil
	}
	if e.context != nil {
		_ = e.context.Uninit()
		e.context.Free()
		e.context = nil
	}
}

func audioDeviceName(deviceType malgo.DeviceType) string {
	if deviceType == malgo.Loopback {
		return "WASAPI loopback"
	}
	return "microphone"
}
