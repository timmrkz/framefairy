package updates

// MakePatch is bsdiff 4.3 by Colin Percival, written again in Go, so the
// release tool makes the patches ApplyPatch reads with Go and the bzip2
// every Mac and every Linux has, and no library of its own. bsdiff's
// licence, BSD-2-Clause:
//
// Copyright 2003-2005 Colin Percival
// All rights reserved
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted providing that the following conditions
// are met:
// 1. Redistributions of source code must retain the above copyright
//    notice, this list of conditions and the following disclaimer.
// 2. Redistributions in binary form must reproduce the above copyright
//    notice, this list of conditions and the following disclaimer in the
//    documentation and/or other materials provided with the distribution.
//
// THIS SOFTWARE IS PROVIDED BY THE AUTHOR ``AS IS'' AND ANY EXPRESS OR
// IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
// WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
// ARE DISCLAIMED.  IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY
// DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
// DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS
// OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION)
// HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT,
// STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING
// IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
// POSSIBILITY OF SUCH DAMAGE.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
)

// bzip2Program packs the blocks of a patch. Go's compress/bzip2 only
// unpacks, and bzip2 packs bsdiff's blocks smaller than flate or zstd
// do, and about as small as xz. Both macOS and Ubuntu keep it there.
const bzip2Program = "/usr/bin/bzip2"

// Bzip2 packs data with the system's bzip2, at its strongest, the way
// bsdiff does. The release tool packs patches with it, and tests pack
// what the app unpacks with it. The app never runs it.
func Bzip2(data []byte) ([]byte, error) {
	cmd := exec.Command(bzip2Program, "-9", "-c")
	cmd.Stdin = bytes.NewReader(data)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("bzip2: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out.Bytes(), nil
}

// MakePatch is the patch in bsdiff's format, BSDIFF40, that ApplyPatch
// makes to from old. It holds a suffix array of old, about 9 bytes for
// each byte of it.
func MakePatch(old, to []byte) ([]byte, error) {
	if len(old) >= math.MaxInt32 {
		return nil, fmt.Errorf("a patch from %d bytes is past what its suffix array counts", len(old))
	}
	ctrl, diff, extra := diffBlocks(old, to)
	var blocks [3][]byte
	for i, raw := range [][]byte{ctrl, diff, extra} {
		packed, err := Bzip2(raw)
		if err != nil {
			return nil, err
		}
		blocks[i] = packed
	}
	patch := []byte("BSDIFF40")
	patch = offtout(patch, len(blocks[0]))
	patch = offtout(patch, len(blocks[1]))
	patch = offtout(patch, len(to))
	for _, b := range blocks {
		patch = append(patch, b...)
	}
	return patch, nil
}

// diffBlocks are the three blocks of a patch from old to to, before they
// are packed: the control block of steps, the differences to the old
// bytes, and the new bytes. old is shorter than math.MaxInt32.
func diffBlocks(old, to []byte) (ctrl, diff, extra []byte) {
	sa := suffixes(old)
	var scan, length, pos, lastScan, lastPos, lastOffset int
	for scan < len(to) {
		oldScore := 0
		scan += length
		for scsc := scan; scan < len(to); scan++ {
			length, pos = longest(sa, old, to[scan:], 0, len(old))
			for ; scsc < scan+length; scsc++ {
				if scsc+lastOffset < len(old) && old[scsc+lastOffset] == to[scsc] {
					oldScore++
				}
			}
			if (length == oldScore && length != 0) || length > oldScore+8 {
				break
			}
			if scan+lastOffset < len(old) && old[scan+lastOffset] == to[scan] {
				oldScore--
			}
		}
		if length == oldScore && scan != len(to) {
			continue
		}
		// How far forward from the last match, and back from this one,
		// the bytes are worth a diff rather than coming as they are.
		s, bestF, lenF := 0, 0, 0
		for i := 0; lastScan+i < scan && lastPos+i < len(old); {
			if old[lastPos+i] == to[lastScan+i] {
				s++
			}
			i++
			if s*2-i > bestF*2-lenF {
				bestF, lenF = s, i
			}
		}
		lenB := 0
		if scan < len(to) {
			s, bestB := 0, 0
			for i := 1; scan >= lastScan+i && pos >= i; i++ {
				if old[pos-i] == to[scan-i] {
					s++
				}
				if s*2-i > bestB*2-lenB {
					bestB, lenB = s, i
				}
			}
		}
		if lastScan+lenF > scan-lenB {
			overlap := lastScan + lenF - (scan - lenB)
			s, best, lens := 0, 0, 0
			for i := range overlap {
				if to[lastScan+lenF-overlap+i] == old[lastPos+lenF-overlap+i] {
					s++
				}
				if to[scan-lenB+i] == old[pos-lenB+i] {
					s--
				}
				if s > best {
					best, lens = s, i+1
				}
			}
			lenF += lens - overlap
			lenB -= lens
		}
		for i := range lenF {
			diff = append(diff, to[lastScan+i]-old[lastPos+i])
		}
		extra = append(extra, to[lastScan+lenF:scan-lenB]...)
		ctrl = offtout(ctrl, lenF)
		ctrl = offtout(ctrl, scan-lenB-(lastScan+lenF))
		ctrl = offtout(ctrl, pos-lenB-(lastPos+lenF))
		lastScan, lastPos, lastOffset = scan-lenB, pos-lenB, pos-scan
	}
	return ctrl, diff, extra
}

// offtout appends a number the way bsdiff writes it, the way offtin reads
// it.
func offtout(b []byte, n int) []byte {
	if n < 0 {
		return binary.LittleEndian.AppendUint64(b, uint64(-n)|1<<63)
	}
	return binary.LittleEndian.AppendUint64(b, uint64(n))
}

// longest is the longest match of to among the suffixes of old that sa
// holds from st to en, and where in old it starts.
func longest(sa []int32, old, to []byte, st, en int) (int, int) {
	for en-st >= 2 {
		x := st + (en-st)/2
		// As bsdiff's memcmp: only as many bytes as both have.
		at := int(sa[x])
		m := min(len(old)-at, len(to))
		if bytes.Compare(old[at:at+m], to[:m]) < 0 {
			st = x
		} else {
			en = x
		}
	}
	a, b := int(sa[st]), int(sa[en])
	x, y := matched(old[a:], to), matched(old[b:], to)
	if x > y {
		return x, a
	}
	return y, b
}

// matched is how many bytes a and b start with alike.
func matched(a, b []byte) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// suffixes is the suffix array of old, with the empty suffix first, by
// Larsson and Sadakane's qsufsort, as bsdiff sorts it. It counts in
// int32, where bsdiff counts in 64 bits, so it holds half the memory, and
// old is shorter than math.MaxInt32.
func suffixes(old []byte) []int32 {
	n := int32(len(old))
	sa, rank := make([]int32, n+1), make([]int32, n+1)
	var buckets [256]int32
	for _, c := range old {
		buckets[c]++
	}
	for i := 1; i < 256; i++ {
		buckets[i] += buckets[i-1]
	}
	for i := 255; i > 0; i-- {
		buckets[i] = buckets[i-1]
	}
	buckets[0] = 0
	for i, c := range old {
		buckets[c]++
		sa[buckets[c]] = int32(i)
	}
	sa[0] = n
	for i, c := range old {
		rank[i] = buckets[c]
	}
	rank[n] = 0
	for i := 1; i < 256; i++ {
		if buckets[i] == buckets[i-1]+1 {
			sa[buckets[i]] = -1
		}
	}
	sa[0] = -1
	for h := int32(1); sa[0] != -(n + 1); h += h {
		length := int32(0)
		i := int32(0)
		for i < n+1 {
			if sa[i] < 0 {
				length -= sa[i]
				i -= sa[i]
				continue
			}
			if length != 0 {
				sa[i-length] = -length
			}
			length = rank[sa[i]] + 1 - i
			split(sa, rank, i, length, h)
			i += length
			length = 0
		}
		if length != 0 {
			sa[i-length] = -length
		}
	}
	for i := range n + 1 {
		sa[rank[i]] = i
	}
	return sa
}

// split sorts the group of sa from start, length long, by the rank h
// bytes on, the step of qsufsort.
func split(sa, rank []int32, start, length, h int32) {
	if length < 16 {
		for k := start; k < start+length; {
			j, x := int32(1), rank[sa[k]+h]
			for i := int32(1); k+i < start+length; i++ {
				if v := rank[sa[k+i]+h]; v < x {
					x, j = v, 0
				}
				if rank[sa[k+i]+h] == x {
					sa[k+j], sa[k+i] = sa[k+i], sa[k+j]
					j++
				}
			}
			for i := range j {
				rank[sa[k+i]] = k + j - 1
			}
			if j == 1 {
				sa[k] = -1
			}
			k += j
		}
		return
	}
	x := rank[sa[start+length/2]+h]
	var jj, kk int32
	for i := start; i < start+length; i++ {
		if v := rank[sa[i]+h]; v < x {
			jj++
		} else if v == x {
			kk++
		}
	}
	jj += start
	kk += jj
	i, j, k := start, int32(0), int32(0)
	for i < jj {
		switch v := rank[sa[i]+h]; {
		case v < x:
			i++
		case v == x:
			sa[i], sa[jj+j] = sa[jj+j], sa[i]
			j++
		default:
			sa[i], sa[kk+k] = sa[kk+k], sa[i]
			k++
		}
	}
	for jj+j < kk {
		if rank[sa[jj+j]+h] == x {
			j++
		} else {
			sa[jj+j], sa[kk+k] = sa[kk+k], sa[jj+j]
			k++
		}
	}
	if jj > start {
		split(sa, rank, start, jj-start, h)
	}
	for i := range kk - jj {
		rank[sa[jj+i]] = kk - 1
	}
	if jj == kk-1 {
		sa[jj] = -1
	}
	if start+length > kk {
		split(sa, rank, kk, start+length-kk, h)
	}
}
