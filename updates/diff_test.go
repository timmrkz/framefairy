package updates

import (
	"bytes"
	"compress/bzip2"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// MakePatch is bsdiff 4.3 written again, so what it makes is held to what
// bsdiff 4.3 itself makes, Debian's 4.3-23, block for block. A MakePatch
// that found no match, or a worse one, would still make a patch ApplyPatch
// reads, only a larger one, and a patch larger than the file's piece is
// dropped by the release tool. Updates would then download every file
// whole, and nothing else would fail. The blocks are compared unpacked,
// since another bzip2 may pack the same bytes otherwise.

// madeByBsdiff is the patch from before to after made once by bsdiff 4.3,
// with before and after written out as they are:
//
//	bsdiff before after testdata/before-after.bsdiff
//
//go:embed testdata/before-after.bsdiff
var madeByBsdiff []byte

// A real program built twice from testdata/program/program.c, the second
// time with a function more and a line of text changed, and the patch
// bsdiff 4.3 made from the first build to the second. gcc 13.3.0 on
// Ubuntu 24.04 builds the two byte for byte again:
//
//	gcc -Os -s -o program-1 program.c
//	gcc -Os -s -DTWO -o program-2 program.c
//	bsdiff program-1 program-2 program-1-2.bsdiff
var (
	//go:embed testdata/program/program-1
	program1 []byte
	//go:embed testdata/program/program-2
	program2 []byte
	//go:embed testdata/program/program-1-2.bsdiff
	program12 []byte
)

// patchedByBsdiff is every pair of files above with the patch bsdiff made
// between them.
func patchedByBsdiff() []struct {
	name        string
	old, to, by []byte
} {
	return []struct {
		name        string
		old, to, by []byte
	}{
		{"a program with bytes in", []byte(before.body), []byte(after.body), madeByBsdiff},
		{"a program built again", program1, program2, program12},
	}
}

// MakePatch makes what bsdiff makes of a program a build changed: the
// same length, and the same steps, differences and new bytes.
func TestMakePatchMakesWhatBsdiffMakes(t *testing.T) {
	t.Parallel()
	for _, c := range patchedByBsdiff() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := MakePatch(c.old, c.to)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(got, []byte("BSDIFF40")) {
				t.Fatalf("it starts %q, not BSDIFF40", got[:min(8, len(got))])
			}
			if g, w := offtin(got[24:32]), offtin(c.by[24:32]); g != w {
				t.Errorf("it says it makes %d bytes, bsdiff %d", g, w)
			}
			for i, name := range []string{"control", "diff", "extra"} {
				g, w := unpackedBlock(t, got, i), unpackedBlock(t, c.by, i)
				if !bytes.Equal(g, w) {
					t.Errorf("its %s block is %d bytes and first differs at byte %d, bsdiff's is %d bytes", name, len(g), firstDifference(g, w), len(w))
				}
			}
		})
	}
}

// What bsdiff itself made, the app's own code applies into the file
// bsdiff made it to. This is the patch the app reads, made by the program
// the format comes from, not by our own MakePatch.
func TestApplyPatchMakesWhatTheBsdiffPatchSays(t *testing.T) {
	t.Parallel()
	for _, c := range patchedByBsdiff() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := ApplyPatch(c.old, c.by, int64(len(c.to)))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, c.to) {
				t.Errorf("it made %d bytes that first differ from the file at byte %d", len(got), firstDifference(got, c.to))
			}
		})
	}
}

// bsdiffProgram, when it is set, is a bsdiff 4.3 run on every case, whose
// patches are written into testdata/bsdiff-cases.txt:
//
//	go test ./updates -run TestMakePatchMakesWhatBsdiffMakesOfEveryChange -bsdiff /usr/bin/bsdiff
//
// A change to the cases, or to how they are drawn, needs this run, since
// the file says what bsdiff made of them.
var bsdiffProgram = flag.String("bsdiff", "", "run this bsdiff 4.3 on every case and write testdata/bsdiff-cases.txt from what it makes")

// bsdiffCasesFile is what bsdiff 4.3 made of every case of bsdiffCases,
// one line each: the case, the length of the file its patch makes, the
// lengths of its control, diff and extra blocks unpacked, and the SHA-256
// of the three blocks one after the other.
//
//go:embed testdata/bsdiff-cases.txt
var bsdiffCasesFile string

// MakePatch makes what bsdiff makes of every kind of file, small and
// large, from bytes of every value to one letter again and again, and of
// every change a build makes to one: bytes changed, put in, taken out,
// moved, repeated, every address after a point moved along, the end cut
// or added to, and several of them at once. And what it makes, ApplyPatch
// makes into the file again.
//
// On the real disk: with -bsdiff it writes the cases for bsdiff to read,
// and the repository's testdata from what it made.
func TestMakePatchMakesWhatBsdiffMakesOfEveryChange(t *testing.T) {
	t.Parallel()
	cases := bsdiffCases()
	want := map[string]string{}
	if *bsdiffProgram != "" {
		var file strings.Builder
		file.WriteString("# What bsdiff 4.3 made of every case of bsdiffCases, see bsdiffProgram.\n")
		fmt.Fprintf(&file, "# %-15s %8s %8s %8s %8s %s\n", "case", "makes", "control", "diff", "extra", "SHA-256 of the three")
		for _, c := range cases {
			line := unreadable
			if len(c.old) > 0 && len(c.to) > 0 {
				patch := runBsdiff(t, c.old, c.to)
				line = blocksLine(int(offtin(patch[24:32])), unpackedBlock(t, patch, 0), unpackedBlock(t, patch, 1), unpackedBlock(t, patch, 2))
			}
			want[c.name] = line
			if f := strings.Fields(line); len(f) == 5 {
				fmt.Fprintf(&file, "%-17s %8s %8s %8s %8s %s\n", c.name, f[0], f[1], f[2], f[3], f[4])
			} else {
				fmt.Fprintf(&file, "%-17s %s\n", c.name, line)
			}
		}
		if err := os.WriteFile(filepath.Join("testdata", "bsdiff-cases.txt"), []byte(file.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		for _, line := range strings.Split(bsdiffCasesFile, "\n") {
			if name, rest, ok := strings.Cut(line, " "); ok && !strings.HasPrefix(line, "#") {
				want[name] = strings.Join(strings.Fields(rest), " ")
			}
		}
	}
	if len(want) != len(cases) {
		t.Fatalf("bsdiff made %d of the %d cases, run the test with -bsdiff", len(want), len(cases))
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctrl, diff, extra := diffBlocks(c.old, c.to)
			if got := blocksLine(len(c.to), ctrl, diff, extra); want[c.name] != unreadable && got != want[c.name] {
				t.Fatalf("%d bytes to %d: it made\n%s\nwhere bsdiff made\n%s", len(c.old), len(c.to), got, want[c.name])
			}
			// The edges go on through the packing and back through
			// ApplyPatch. Packing all 400 drawn cases too took most of
			// the test's time and checked bzip2, not the blocks.
			if strings.HasPrefix(c.name, "seed-") {
				return
			}
			patch, err := MakePatch(c.old, c.to)
			if err != nil {
				t.Fatal(err)
			}
			made, err := ApplyPatch(c.old, patch, int64(len(c.to)))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(made, c.to) {
				t.Errorf("the patch made %d bytes that first differ from the file at byte %d", len(made), firstDifference(made, c.to))
			}
		})
	}
}

// unreadable stands in the file for a case bsdiff 4.3 as Debian builds it
// cannot read, an empty file, which it maps into memory and an empty file
// cannot be. What MakePatch makes of one is still made into the file
// again.
const unreadable = "empty"

// runBsdiff is the patch bsdiffProgram makes from old to to.
//
// On the real disk: bsdiff is another program, which reads and writes
// files.
func runBsdiff(t *testing.T, old, to []byte) []byte {
	t.Helper()
	dir := t.TempDir()
	o, n, p := filepath.Join(dir, "old"), filepath.Join(dir, "new"), filepath.Join(dir, "patch")
	for path, body := range map[string][]byte{o: old, n: to} {
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command(*bsdiffProgram, o, n, p).CombinedOutput(); err != nil {
		t.Fatalf("bsdiff: %v: %s", err, out)
	}
	patch, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

// blocksLine is what a patch holds, the way testdata/bsdiff-cases.txt
// says it: the length it makes, the lengths of its blocks unpacked, and
// the SHA-256 of them one after the other.
func blocksLine(makes int, ctrl, diff, extra []byte) string {
	h := sha256.New()
	line := strconv.Itoa(makes)
	for _, block := range [][]byte{ctrl, diff, extra} {
		h.Write(block)
		line += " " + strconv.Itoa(len(block))
	}
	return line + " " + hex.EncodeToString(h.Sum(nil))
}

// unpackedBlock is the block i of a patch, unpacked: control, diff or
// extra.
func unpackedBlock(t *testing.T, patch []byte, i int) []byte {
	t.Helper()
	ctrl, diff := offtin(patch[8:16]), offtin(patch[16:24])
	ends := []int64{patchHeader, patchHeader + ctrl, patchHeader + ctrl + diff, int64(len(patch))}
	raw, err := io.ReadAll(bzip2.NewReader(bytes.NewReader(patch[ends[i]:ends[i+1]])))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// firstDifference is where a and b first differ, or the length of the
// shorter when one starts the other.
func firstDifference(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// A bsdiffCase is a file and the file a build could make of it.
type bsdiffCase struct {
	name    string
	old, to []byte
}

// bsdiffCases are the files bsdiff 4.3 was run on: first the edges, then
// files of every kind drawn from a seed and changed one to ten times.
func bsdiffCases() []bsdiffCase {
	anything := drawFor(1).bytes(4096)
	everyValue, backwards := make([]byte, 768), make([]byte, 768)
	for i := range everyValue {
		everyValue[i], backwards[i] = byte(i), byte(767-i)
	}
	zeros, marked := make([]byte, 8192), make([]byte, 8192)
	marked[4000] = 0xff
	cases := []bsdiffCase{
		{"empty-to-empty", nil, nil},
		{"empty-to-a-file", nil, anything[:100]},
		{"a-file-to-empty", anything[:100], nil},
		{"one-byte-kept", []byte{7}, []byte{7}},
		{"one-byte-changed", []byte{7}, []byte{8}},
		{"the-same-file", anything, anything},
		{"every-value", everyValue, backwards},
		{"zeros-marked", zeros, marked},
		{"a-letter-more", bytes.Repeat([]byte("a"), 1000), bytes.Repeat([]byte("a"), 1500)},
		{"a-letter-less", bytes.Repeat([]byte("a"), 1500), bytes.Repeat([]byte("a"), 1000)},
		{"halves-swapped", anything, append(slices.Clone(anything[2048:]), anything[:2048]...)},
		// A step back that reaches the first byte of the old file, which
		// a search back one byte short of it misses.
		{"back-to-the-start", []byte("GGCGGAGAGATCAAGATCAGACCAATATCGTC"), []byte("GGCGGCAGAGAGATCAAGATACCAATATCGTC")},
	}
	for seed := range 400 {
		d := drawFor(100 + uint64(seed))
		old := fileOfKind(d, d.below([...]int{16, 256, 4096, 20000}[d.below(4)]+1))
		to := slices.Clone(old)
		for range 1 + d.below(10) {
			to = changed(d, to)
		}
		cases = append(cases, bsdiffCase{"seed-" + strconv.Itoa(seed), old, to})
	}
	return cases
}

// draw gives the same numbers on every machine and with every Go: the
// words ChaCha8 makes, which its specification fixes, and nothing that
// math/rand/v2 adds on top of them.
type draw struct{ c *rand.ChaCha8 }

func drawFor(seed uint64) draw {
	var s [32]byte
	binary.LittleEndian.PutUint64(s[:], seed)
	return draw{rand.NewChaCha8(s)}
}

// below is a number from 0 up to n, and 0 when n is 0.
func (d draw) below(n int) int {
	if n <= 0 {
		return 0
	}
	return int(d.c.Uint64() % uint64(n))
}

func (d draw) bytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(d.c.Uint64())
	}
	return b
}

// fileOfKind is a file n bytes long of one of the kinds that sort and
// match differently: any bytes, two letters, four letters, zeros, a few
// bytes again and again, machine code whose words are addresses close
// together, and text.
func fileOfKind(d draw, n int) []byte {
	b := make([]byte, n)
	switch d.below(7) {
	case 0:
		copy(b, d.bytes(n))
	case 1:
		for i := range b {
			b[i] = "ab"[d.below(2)]
		}
	case 2:
		for i := range b {
			b[i] = "ACGT"[d.below(4)]
		}
	case 3:
	case 4:
		unit := d.bytes(1 + d.below(7))
		for i := range b {
			b[i] = unit[i%len(unit)]
			if d.below(64) == 0 {
				b[i] = byte(d.below(256))
			}
		}
	case 5:
		for i := 0; i+4 <= n; i += 4 {
			w := uint32(d.c.Uint64())
			if d.below(2) == 0 {
				w = 0x400000 + 4*uint32(d.below(1<<14))
			}
			binary.LittleEndian.PutUint32(b[i:], w)
		}
	case 6:
		words := []string{"the ", "clip ", "video ", "search ", "\n", "a ", "caption ", "of "}
		var text []byte
		for len(text) < n {
			text = append(text, words[d.below(len(words))]...)
		}
		copy(b, text)
	}
	return b
}

// changed is b with one change a build could make to it.
func changed(d draw, b []byte) []byte {
	at := d.below(len(b) + 1)
	n := 1 + d.below(1+min(len(b)/4, 300))
	end := min(at+n, len(b))
	switch d.below(8) {
	case 0: // bytes changed
		copy(b[at:end], d.bytes(end-at))
	case 1: // bytes put in
		return slices.Insert(b, at, d.bytes(n)...)
	case 2: // bytes taken out
		return slices.Delete(b, at, end)
	case 3: // a block moved
		block := slices.Clone(b[at:end])
		b = slices.Delete(b, at, end)
		return slices.Insert(b, d.below(len(b)+1), block...)
	case 4: // every address after a point moved along
		by := uint32(4 * (1 + d.below(64)))
		for i := at &^ 3; i+4 <= len(b); i += 4 {
			binary.LittleEndian.PutUint32(b[i:], binary.LittleEndian.Uint32(b[i:])+by)
		}
	case 5: // bytes added at the end
		return append(b, d.bytes(n)...)
	case 6: // the end cut off
		return b[:at]
	case 7: // a block repeated somewhere else
		return slices.Insert(b, d.below(len(b)+1), slices.Clone(b[at:end])...)
	}
	return b
}

// suffixes sorts every suffix of a file, the empty one first, written out
// here by hand: files of one letter, of a few letters again and again,
// the textbook ones, and the lowest and highest byte. Groups of 16 and
// more are sorted another way than smaller ones, so some files have them.
func TestSuffixesSortsEverySuffix(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		old  string
		want []int32
	}{
		{"", []int32{0}},
		{"a", []int32{1, 0}},
		{"aaaa", []int32{4, 3, 2, 1, 0}},
		{"abab", []int32{4, 2, 0, 3, 1}},
		{"banana", []int32{6, 5, 3, 1, 0, 4, 2}},
		{"mississippi", []int32{11, 10, 7, 4, 1, 0, 9, 8, 6, 3, 5, 2}},
		{"\xff\x00\xff", []int32{3, 1, 2, 0}},
		{"\x00\x00\xff\x00", []int32{4, 3, 0, 1, 2}},
		{"aaaaaaaaaaaaaaaaaaaa", []int32{20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}},
		{"abababababababababababababababababababab", []int32{
			40, 38, 36, 34, 32, 30, 28, 26, 24, 22, 20, 18, 16, 14, 12, 10, 8, 6, 4, 2, 0,
			39, 37, 35, 33, 31, 29, 27, 25, 23, 21, 19, 17, 15, 13, 11, 9, 7, 5, 3, 1,
		}},
		{"cbacbacbacbacbacbacb", []int32{20, 17, 14, 11, 8, 5, 2, 19, 16, 13, 10, 7, 4, 1, 18, 15, 12, 9, 6, 3, 0}},
	} {
		if got := suffixes([]byte(c.old)); !slices.Equal(got, c.want) {
			t.Errorf("the suffixes of %q are in the order\n%v, not\n%v", c.old, got, c.want)
		}
	}
}

// suffixes sorts the suffixes of files of every kind the way a plain sort
// of them does, which is slow but cannot be wrong.
func TestSuffixesSortsAsAPlainSortDoes(t *testing.T) {
	t.Parallel()
	for seed := range 300 {
		d := drawFor(1_000_000 + uint64(seed))
		old := fileOfKind(d, d.below(3000))
		want := make([]int32, len(old)+1)
		for i := range want {
			want[i] = int32(i)
		}
		slices.SortFunc(want, func(a, b int32) int { return bytes.Compare(old[a:], old[b:]) })
		if got := suffixes(old); !slices.Equal(got, want) {
			t.Fatalf("seed %d, %d bytes: the suffixes first differ at %d", seed, len(old), firstDifferentSuffix(got, want))
		}
	}
}

func firstDifferentSuffix(a, b []int32) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// longest finds the longest match there is anywhere in the old file, and
// where it is, the way a search of every place for it does, as long as no
// end of the old file is the start of what it looks for. Such an end sorts
// before longer matches but stops the search, and bsdiff 4.3's search is
// led off by it too, so MakePatch keeps that and makes what bsdiff makes.
func TestLongestFindsTheLongestMatch(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		old, to string
		n, at   int
	}{
		{"", "abc", 0, 0},
		{"abc", "", 0, 0},
		{"xyzabc", "abc", 3, 3},
		{"abcabd", "abd", 3, 3},
		{"aab", "abz", 2, 1},
		// bsdiff's own miss, worked through by hand: the middle suffix,
		// abcxa, starts with abc, so the search goes left, where the end
		// a is the start of abc, so it goes left again and takes a.
		{"abcxa", "abc", 1, 4},
	} {
		n, at := longest(suffixes([]byte(c.old)), []byte(c.old), []byte(c.to), 0, len(c.old))
		if n != c.n || at != c.at {
			t.Errorf("%q in %q: %d bytes at %d, not %d at %d", c.to, c.old, n, at, c.n, c.at)
		}
	}
	searched, shortOfTheBest := 0, 0
	for seed := range 200 {
		d := drawFor(2_000_000 + uint64(seed))
		old := fileOfKind(d, d.below(500))
		to := changed(d, changed(d, slices.Clone(old)))
		sa := suffixes(old)
		for range 10 {
			from := to[d.below(len(to)+1):]
			best, endStartsIt := 0, false
			for p := range old {
				n := 0
				for n < len(from) && p+n < len(old) && old[p+n] == from[n] {
					n++
				}
				best = max(best, n)
				endStartsIt = endStartsIt || (p+n == len(old) && n < len(from))
			}
			n, at := longest(sa, old, from, 0, len(old))
			if at < 0 || at+n > len(old) || !bytes.Equal(old[at:at+n], from[:n]) {
				t.Fatalf("seed %d: the %d bytes at %d of the old file are not the match", seed, n, at)
			}
			if n > best {
				t.Fatalf("seed %d: it found a match of %d bytes where the longest is %d", seed, n, best)
			}
			if endStartsIt {
				if n < best {
					shortOfTheBest++
				}
				continue
			}
			searched++
			if n != best {
				t.Fatalf("seed %d: it found a match of %d bytes where the longest is %d", seed, n, best)
			}
		}
	}
	if searched < 1000 || shortOfTheBest == 0 {
		t.Errorf("%d searches had no end of the file at the start, and %d fell short, too few to show either", searched, shortOfTheBest)
	}
}

// matched counts the bytes two slices start with alike, and stops at the
// shorter.
func TestMatchedCountsTheBytesAlike(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "abc", 0},
		{"abc", "abd", 2},
		{"abc", "abc", 3},
		{"abc", "ab", 2},
		{"xbc", "abc", 0},
	} {
		if got := matched([]byte(c.a), []byte(c.b)); got != c.want {
			t.Errorf("%q and %q start with %d alike, not %d", c.a, c.b, got, c.want)
		}
	}
}

// offtout writes a number the way bsdiff writes it, eight bytes, the low
// byte first, and the top bit for a minus, which is not two's complement.
// offtin reads each back.
func TestOfftoutWritesNumbersAsBsdiffDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n    int
		want string
	}{
		{0, "0000000000000000"},
		{1, "0100000000000000"},
		{-1, "0100000000000080"},
		{258, "0201000000000000"},
		{-258, "0201000000000080"},
		{1 << 40, "0000000000010000"},
		{1 << 62, "0000000000000040"},
		{-(1 << 62), "00000000000000c0"},
		{math.MaxInt64, "ffffffffffffff7f"},
		{-math.MaxInt64, "ffffffffffffffff"},
	} {
		got := offtout(nil, c.n)
		if hex.EncodeToString(got) != c.want {
			t.Errorf("%d is written %x, not %s", c.n, got, c.want)
		}
		if back := offtin(got); back != int64(c.n) {
			t.Errorf("%d is read back as %d", c.n, back)
		}
	}
	if got := offtout([]byte("BSDIFF40"), 3); string(got[:8]) != "BSDIFF40" || len(got) != 16 {
		t.Errorf("it wrote %q, not the number after what was there", got)
	}
	minusZero, _ := hex.DecodeString("0000000000000080")
	if got := offtin(minusZero); got != 0 {
		t.Errorf("a minus zero is read as %d", got)
	}
}

// Bzip2 packs at bzip2's strongest, the 900 KB blocks of -9, what Go's
// own bzip2 unpacks to the same bytes: nothing, one byte, a megabyte of
// zeros, which it packs to almost nothing, and bytes that do not pack.
func TestBzip2PacksWhatGoUnpacks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		data     []byte
		packedTo int
	}{
		{"nothing", nil, 14},
		{"one byte", []byte{0}, 37},
		{"zeros", make([]byte, 1<<20), 100},
		{"any bytes", drawFor(3).bytes(300 << 10), 300<<10 + 2000},
	} {
		packed, err := Bzip2(c.data)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(packed, []byte("BZh9")) {
			t.Errorf("%s: it starts %q, not with bzip2's mark for -9", c.name, packed[:min(4, len(packed))])
		}
		if len(packed) > c.packedTo {
			t.Errorf("%s: %d bytes are packed into %d, more than %d", c.name, len(c.data), len(packed), c.packedTo)
		}
		got, err := io.ReadAll(bzip2.NewReader(bytes.NewReader(packed)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !bytes.Equal(got, c.data) {
			t.Errorf("%s: %d bytes unpack to %d other bytes", c.name, len(c.data), len(got))
		}
	}
}
