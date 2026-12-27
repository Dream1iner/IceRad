package main

import (
	"io"
	"sync"

	"github.com/ebitengine/oto/v3"
)

// speaker plays sound through the system AudioQueue. The device is opened when
// the first station starts, not when the app launches.
type speaker struct {
	mu   sync.Mutex
	ctx  *oto.Context
	rate int
}

func (s *speaker) open(pcm io.Reader, sampleRate int) (voice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil {
		ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
			SampleRate:   sampleRate,
			ChannelCount: 2,
			Format:       oto.FormatSignedInt16LE,
		})
		if err != nil {
			return nil, err
		}
		<-ready
		s.ctx, s.rate = ctx, sampleRate
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	p := s.ctx.NewPlayer(newResampler(pcm, sampleRate, s.rate))
	p.SetVolume(0) // silent until the player sets the volume
	p.Play()
	return p, nil
}

func (s *speaker) resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		s.ctx.Resume()
	}
}

func (s *speaker) suspend() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		s.ctx.Suspend()
	}
}
