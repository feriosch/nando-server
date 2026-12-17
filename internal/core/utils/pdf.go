package utils

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/samber/mo"
)

// pdfTimeout bounds each poppler program Nando runs on a PDF, so a PDF that
// makes one hang can't hold the run's Tool call.
const pdfTimeout = 30 * time.Second

// pdfSignatureWithin is how far into a file a PDF's signature may start: the
// PDF spec, and poppler, allow bytes before it.
const pdfSignatureWithin = 1024

// PDF is a PDF on disk, for poppler's programs (ADR 0008), which run apart
// from Nando so that a PDF that crashes one can't crash the server.
type PDF struct {
	path string
}

// IsPDF tells a PDF from the other files Nando keeps, which are CSVs, by the
// signature a PDF starts with, within its first pdfSignatureWithin bytes.
func IsPDF(data []byte) bool {
	return bytes.Contains(data[:min(len(data), pdfSignatureWithin)], []byte("%PDF-"))
}

// OpenPDF writes data to a temporary file. Close removes it.
func OpenPDF(data []byte) mo.Result[PDF] {
	f, err := os.CreateTemp("", "nando-*.pdf")
	if err != nil {
		return mo.Err[PDF](err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		_ = os.Remove(f.Name())
		return mo.Err[PDF](err)
	}
	return mo.Ok(PDF{path: f.Name()})
}

func (p PDF) Close() {
	_ = os.Remove(p.path)
}

// run runs a poppler program on the PDF with args before its path and after
// it, and returns what it printed.
func (p PDF) run(ctx context.Context, program string, args []string, after ...string) mo.Result[[]byte] {
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, append(append(args, p.path), after...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return mo.Errf[[]byte]("%s isn't installed: the server needs poppler-utils", program)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return mo.Errf[[]byte]("the PDF took too long to read: try fewer pages at a time, with pages")
		}
		return mo.Err[[]byte](ErrUnreadablePDF)
	}
	return mo.Ok(out.Bytes())
}

// pagesLine is the line of pdfinfo's output that counts the pages.
var pagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)\s*$`)

// PageCount is how many pages the PDF has.
func (p PDF) PageCount(ctx context.Context) mo.Result[int] {
	outRes := p.run(ctx, "pdfinfo", nil)
	if outRes.IsError() {
		return mo.Err[int](outRes.Error())
	}
	match := pagesLine.FindSubmatch(outRes.MustGet())
	if match == nil {
		return mo.Err[int](ErrUnreadablePDF)
	}
	return mo.TupleToResult(strconv.Atoi(string(match[1])))
}

// Text is the text of pages first to last, one string per page, each without
// the spaces and line breaks around it.
func (p PDF) Text(ctx context.Context, first, last int) mo.Result[[]string] {
	outRes := p.run(ctx, "pdftotext", []string{"-q", "-enc", "UTF-8", "-f", strconv.Itoa(first), "-l", strconv.Itoa(last)}, "-")
	if outRes.IsError() {
		return mo.Err[[]string](outRes.Error())
	}
	// pdftotext ends every page with a form feed.
	pages := strings.Split(string(outRes.MustGet()), "\f")
	texts := make([]string, last-first+1)
	for i := range texts {
		if i < len(pages) {
			texts[i] = strings.TrimSpace(pages[i])
		}
	}
	return mo.Ok(texts)
}

// maxPageSide is the longest side, in pixels, of a page drawn as an image:
// as for photos, enough to read it, at about 1,500 tokens.
const maxPageSide = 1280

// Images draws pages first to last as JPEGs.
func (p PDF) Images(ctx context.Context, first, last int) mo.Result[[][]byte] {
	dir, err := os.MkdirTemp("", "nando-pages-*")
	if err != nil {
		return mo.Err[[][]byte](err)
	}
	defer os.RemoveAll(dir)
	drawRes := p.run(ctx, "pdftoppm", []string{"-q", "-jpeg", "-scale-to", strconv.Itoa(maxPageSide),
		"-f", strconv.Itoa(first), "-l", strconv.Itoa(last)}, filepath.Join(dir, "page"))
	if drawRes.IsError() {
		return mo.Err[[][]byte](drawRes.Error())
	}
	// pdftoppm names each page-<n>.jpg, with n zero-padded to the
	// width of the last page's number, so their names sort in page order.
	names, err := filepath.Glob(filepath.Join(dir, "page-*.jpg"))
	if err != nil {
		return mo.Err[[][]byte](err)
	}
	sort.Strings(names)
	images := make([][]byte, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return mo.Err[[][]byte](err)
		}
		images = append(images, data)
	}
	return mo.Ok(images)
}
