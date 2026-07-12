package main

import (
	"encoding/binary"
	"testing"
)

func TestMixPCM16AveragesSources(t *testing.T) {
	left := make([]byte, audioChunkBytes)
	right := make([]byte, audioChunkBytes)
	negative := int16(-4000)
	for i := 0; i < audioChunkBytes; i += 2 {
		binary.LittleEndian.PutUint16(left[i:], uint16(int16(12000)))
		binary.LittleEndian.PutUint16(right[i:], uint16(negative))
	}
	mixed := mixPCM16(left, right, len(left), len(right))
	if got := int16(binary.LittleEndian.Uint16(mixed)); got != 4000 {
		t.Fatalf("expected 4000, got %d", got)
	}
}

func TestMixPCM16DoesNotHalveSingleSource(t *testing.T) {
	left := make([]byte, audioChunkBytes)
	for i := 0; i < audioChunkBytes; i += 2 {
		binary.LittleEndian.PutUint16(left[i:], uint16(int16(9000)))
	}
	mixed := mixPCM16(left, make([]byte, audioChunkBytes), len(left), 0)
	if got := int16(binary.LittleEndian.Uint16(mixed)); got != 9000 {
		t.Fatalf("expected 9000, got %d", got)
	}
}
