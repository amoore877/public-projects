package main

import (
	"crypto/rand"
	"encoding/binary"
)

// randomSeed picks a seed for runs that don't give one: never 0, and small
// enough to type back in.
func randomSeed() uint64 {
	var b [8]byte
	rand.Read(b[:])
	return binary.LittleEndian.Uint64(b[:])%999_999 + 1
}
