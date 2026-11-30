package updates

import (
	"bytes"
	"compress/bzip2"
	_ "embed"
	"io"
	"testing"
)

// madeByBsdiff is the patch from before to after made once by bsdiff 4.3,
// Debian's 4.3-23, with before and after written out as they are:
//
//	bsdiff before after testdata/before-after.bsdiff
//
//go:embed testdata/before-after.bsdiff
var madeByBsdiff []byte

// MakePatch makes the patch bsdiff 4.3 makes, step for step. A MakePatch
// that found no match would still make a patch ApplyPatch reads, but one
// larger than the file's piece, which the release tool drops, so updates
// would download every file whole and nothing else would fail. The blocks
// are compared unpacked, since another bzip2 may pack the same bytes
// otherwise.
func TestMakePatchMakesWhatBsdiffMakes(t *testing.T) {
	t.Parallel()
	got, err := MakePatch([]byte(before.body), []byte(after.body))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[24:32], madeByBsdiff[24:32]) {
		t.Fatalf("it says it makes %d bytes, bsdiff %d", offtin(got[24:32]), offtin(madeByBsdiff[24:32]))
	}
	for i, name := range []string{"control", "diff", "extra"} {
		if g, w := unpackedBlock(t, got, i), unpackedBlock(t, madeByBsdiff, i); !bytes.Equal(g, w) {
			t.Errorf("its %s block is %d bytes, not the %d bytes bsdiff makes", name, len(g), len(w))
		}
	}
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
