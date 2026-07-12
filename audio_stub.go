//go:build !windows

package main

type stubAudioEngine struct{}

func newAudioEngine() (AudioEngine, error) { return &stubAudioEngine{}, nil }

func (s *stubAudioEngine) Start(_ string, _ bool, _ func([]byte), _ func(float64)) error {
	return nil
}
func (s *stubAudioEngine) Stop()                       {}
func (s *stubAudioEngine) PlayPCM16(_ []byte)          {}
func (s *stubAudioEngine) SetVolume(_ float64, _ bool) {}
func (s *stubAudioEngine) Close()                      {}
