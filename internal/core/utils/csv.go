package utils

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samber/mo"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/unicode"
)

const maxLinesRead = 300

// maxCSVBytes caps an answer's text, though it always has at least one line.
const maxCSVBytes = 100_000

// CSVAnswerJSON is what messenger_get_file answers about a CSV.
type CSVAnswerJSON struct {
	Encoding  string `json:"encoding"` // what the file was in: utf-8, utf-16 or shift_jis
	LineCount int    `json:"lineCount"`
	FromLine  int    `json:"fromLine"`
	ToLine    int    `json:"toLine"`
	Text      string `json:"text"` // in UTF-8, the lines joined by \n
}

// ReadCSV reads the lines asked for, such as "301-600", or the first ones if lines is empty.
func ReadCSV(data []byte, lines string) mo.Result[CSVAnswerJSON] {
	decodedRes := csvText(data)
	if decodedRes.IsError() {
		return mo.Err[CSVAnswerJSON](decodedRes.Error())
	}
	decoded := decodedRes.MustGet()
	text := strings.TrimRight(strings.ReplaceAll(decoded.text, "\r\n", "\n"), "\n")
	all := strings.Split(text, "\n")
	if text == "" {
		all = nil
	}
	spanRes := lineRange(lines, len(all))
	if spanRes.IsError() {
		return mo.Err[CSVAnswerJSON](spanRes.Error())
	}
	span := spanRes.MustGet()
	answer := CSVAnswerJSON{Encoding: decoded.encoding, LineCount: len(all), FromLine: span.first, ToLine: span.last}
	if len(all) == 0 {
		return mo.Ok(answer)
	}
	size := 0
	for i := span.first; i <= span.last; i++ {
		size += len(all[i-1]) + 1
		if size > maxCSVBytes && i > span.first {
			answer.ToLine = i - 1
			break
		}
	}
	answer.Text = strings.Join(all[span.first-1:answer.ToLine], "\n")
	return mo.Ok(answer)
}

type decodedCSV struct {
	text, encoding string
}

// csvText tries UTF-16, by its BOM, then UTF-8, then Shift_JIS, as Japanese banks write.
func csvText(data []byte) mo.Result[decodedCSV] {
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
		if err != nil || bytes.ContainsRune(decoded, utf8.RuneError) {
			return mo.Errf[decodedCSV]("the file can't be read: it isn't valid UTF-16 text")
		}
		return mo.Ok(decodedCSV{text: string(decoded), encoding: "utf-16"})
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return mo.Errf[decodedCSV]("the file can't be read: it isn't a CSV or a PDF")
	}
	if utf8.Valid(data) {
		return mo.Ok(decodedCSV{text: strings.TrimPrefix(string(data), "\uFEFF"), encoding: "utf-8"})
	}
	decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(data)
	if err != nil || bytes.ContainsRune(decoded, utf8.RuneError) {
		return mo.Errf[decodedCSV]("the file can't be read: it is neither UTF-8 nor Shift_JIS text")
	}
	return mo.Ok(decodedCSV{text: string(decoded), encoding: "shift_jis"})
}

// lineSpan includes both ends.
type lineSpan struct {
	first, last int
}

// lineRange cuts a range longer than maxLinesRead short. An empty CSV answers no lines.
func lineRange(lines string, count int) mo.Result[lineSpan] {
	lines = strings.TrimSpace(lines)
	first, last := 1, count
	if lines != "" {
		from, to, isRange := strings.Cut(lines, "-")
		if !isRange {
			to = from
		}
		var errFrom, errTo error
		first, errFrom = strconv.Atoi(strings.TrimSpace(from))
		last, errTo = strconv.Atoi(strings.TrimSpace(to))
		if errFrom != nil || errTo != nil {
			return mo.Errf[lineSpan]("lines %q isn't a line or a range of lines, such as 3 or 301-600", lines)
		}
		if first < 1 || first > last || last > count {
			return mo.Errf[lineSpan]("lines %q isn't in the CSV, which has %d lines", lines, count)
		}
	}
	if count == 0 {
		return mo.Ok(lineSpan{})
	}
	return mo.Ok(lineSpan{first: first, last: min(last, first+maxLinesRead-1)})
}
