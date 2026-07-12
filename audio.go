package main

import (
	"encoding/binary"
	"math"
	"sync"
)

const audioChunkBytes = 3200 // 100ms of mono PCM16 at 16kHz.

type AudioEngine interface {
	Start(source string, excludeOwnPlayback bool, sink func([]byte), level func(float64)) error
	Stop()
	PlayPCM16(data []byte)
	SetVolume(volume float64, muted bool)
	Close()
}

type byteQueue struct {
	mu       sync.Mutex
	data     []byte
	maxBytes int
}

func newByteQueue(maxBytes int) *byteQueue {
	return &byteQueue{maxBytes: maxBytes}
}

func (q *byteQueue) Write(data []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.data = append(q.data, data...)
	if overflow := len(q.data) - q.maxBytes; overflow > 0 {
		copy(q.data, q.data[overflow:])
		q.data = q.data[:q.maxBytes]
	}
}

func (q *byteQueue) Read(target []byte) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := copy(target, q.data)
	copy(q.data, q.data[n:])
	q.data = q.data[:len(q.data)-n]
	return n
}

func (q *byteQueue) Reset() {
	q.mu.Lock()
	q.data = q.data[:0]
	q.mu.Unlock()
}

type pcmChunker struct {
	mu      sync.Mutex
	pending []byte
	sink    func([]byte)
}

func newPCMChunker(sink func([]byte)) *pcmChunker {
	return &pcmChunker{sink: sink}
}

func (c *pcmChunker) Append(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = append(c.pending, data...)
	for len(c.pending) >= audioChunkBytes {
		chunk := append([]byte(nil), c.pending[:audioChunkBytes]...)
		copy(c.pending, c.pending[audioChunkBytes:])
		c.pending = c.pending[:len(c.pending)-audioChunkBytes]
		c.sink(chunk)
	}
}

func pcmLevel(data []byte) float64 {
	count := len(data) / 2
	if count == 0 {
		return 0
	}
	var sum float64
	for i := 0; i+1 < len(data); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(data[i:]))) / 32768
		sum += sample * sample
	}
	return math.Min(1, math.Sqrt(sum/float64(count))*3.2)
}

func mixPCM16(left, right []byte, leftN, rightN int) []byte {
	result := make([]byte, audioChunkBytes)
	for i := 0; i+1 < audioChunkBytes; i += 2 {
		var total int32
		var sources int32
		if i+1 < leftN {
			total += int32(int16(binary.LittleEndian.Uint16(left[i:])))
			sources++
		}
		if i+1 < rightN {
			total += int32(int16(binary.LittleEndian.Uint16(right[i:])))
			sources++
		}
		if sources > 0 {
			total /= sources
		}
		binary.LittleEndian.PutUint16(result[i:], uint16(int16(total)))
	}
	return result
}
