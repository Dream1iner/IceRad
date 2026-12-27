package main

import (
	"encoding/binary"
	"io"
)

const frameSize = 4 // 16 bit, stereo

// resampler converts PCM between sample rates with linear interpolation. It is
// needed only if stations use different rates: the audio device is opened once,
// at the rate of the first station played.
type resampler struct {
	r          io.Reader
	step       float64 // input frames per output frame
	pos        float64 // position between prev and next, 0..1
	prev, next [2]float64
	primed     bool
}

func newResampler(r io.Reader, from, to int) io.Reader {
	if from == to {
		return r
	}
	return &resampler{r: r, step: float64(from) / float64(to)}
}

func (s *resampler) advance() error {
	var b [frameSize]byte
	if _, err := io.ReadFull(s.r, b[:]); err != nil {
		return err
	}
	s.prev = s.next
	s.next[0] = float64(int16(binary.LittleEndian.Uint16(b[0:])))
	s.next[1] = float64(int16(binary.LittleEndian.Uint16(b[2:])))
	return nil
}

func (s *resampler) Read(p []byte) (int, error) {
	if !s.primed {
		for range 2 {
			if err := s.advance(); err != nil {
				return 0, err
			}
		}
		s.primed = true
	}
	n := 0
	for n+frameSize <= len(p) {
		for s.pos >= 1 {
			if err := s.advance(); err != nil {
				return n, err
			}
			s.pos--
		}
		for c := range 2 {
			v := s.prev[c] + (s.next[c]-s.prev[c])*s.pos
			binary.LittleEndian.PutUint16(p[n+c*2:], uint16(int16(v)))
		}
		s.pos += s.step
		n += frameSize
	}
	return n, nil
}
