package markdown

import (
	"strconv"
	"strings"
)

const (
	sgrBold = iota
	sgrFaint
	sgrItalic
	sgrUnderline
	sgrBlink
	sgrReverse
	sgrHidden
	sgrStrike
	sgrOverline
	sgrFont
	sgrSpacing
	sgrFrame
	sgrIdeogram
	sgrScript
	sgrForeground
	sgrBackground
	sgrUnderlineColor
	sgrAttributes
)

// sgrState is the SGR styling active at a point in wrapped text, with one
// value per attribute, so replaying it at a line break stays bounded however
// many codes the text holds.
type sgrState struct {
	attrs [sgrAttributes]string
}

// applyCodes folds the SGR sequences in s into the state. Other sequences,
// such as hyperlinks, are line-local and ignored.
func (st *sgrState) applyCodes(s string) {
	st.writeText(nil, s, "")
}

// writeText writes s to out, when not nil, folding its SGR sequences into
// the state. Input styling only adds to the renderer's: a sequence turning
// attributes off is followed by restore and the remaining state, so the
// result does not depend on where inline runs split.
func (st *sgrState) writeText(out *strings.Builder, s, restore string) {
	written := 0
	for i := strings.IndexByte(s, '\x1b'); i >= 0; {
		end, kind := scanAnsiSequence(s, i)
		if kind == '[' {
			if params, ok := sgrParams(s[i:end]); ok && st.apply(params) && out != nil && restore != "" {
				out.WriteString(s[written:end])
				out.WriteString(restore)
				st.writeTo(out)
				written = end
			}
		}
		next := strings.IndexByte(s[end:], '\x1b')
		if next < 0 {
			break
		}
		i = end + next
	}
	if out != nil {
		out.WriteString(s[written:])
	}
}

// apply folds one sequence's parameters into the state and reports whether
// they turn any attribute off.
func (st *sgrState) apply(params string) (cleared bool) {
	off := func(attrs ...int) {
		for _, a := range attrs {
			st.attrs[a] = ""
		}
		cleared = true
	}
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		p := ps[i]
		head, sub, colon := strings.Cut(p, ":")
		n := 0
		if head != "" {
			var err error
			if n, err = strconv.Atoi(head); err != nil {
				continue
			}
		}
		switch {
		case n == 0:
			*st = sgrState{}
			cleared = true
		case n == 1:
			st.attrs[sgrBold] = p
		case n == 2:
			st.attrs[sgrFaint] = p
		case n == 22:
			off(sgrBold, sgrFaint)
		case n == 3, n == 20:
			// Italic and fraktur share reset 23.
			st.attrs[sgrItalic] = p
		case n == 4 && colon && sub == "0", n == 24:
			off(sgrUnderline)
		case n == 4, n == 21:
			st.attrs[sgrUnderline] = p
		case n == 5, n == 6:
			st.attrs[sgrBlink] = p
		case n == 7:
			st.attrs[sgrReverse] = p
		case n == 8:
			st.attrs[sgrHidden] = p
		case n == 9:
			st.attrs[sgrStrike] = p
		case n == 23:
			off(sgrItalic)
		case n == 25:
			off(sgrBlink)
		case n == 27:
			off(sgrReverse)
		case n == 28:
			off(sgrHidden)
		case n == 29:
			off(sgrStrike)
		case n == 53:
			st.attrs[sgrOverline] = p
		case n == 55:
			off(sgrOverline)
		case n >= 11 && n <= 19:
			st.attrs[sgrFont] = p
		case n == 10:
			off(sgrFont)
		case n == 26:
			st.attrs[sgrSpacing] = p
		case n == 50:
			off(sgrSpacing)
		case n == 51, n == 52:
			st.attrs[sgrFrame] = p
		case n == 54:
			off(sgrFrame)
		case n >= 60 && n <= 64:
			st.attrs[sgrIdeogram] = p
		case n == 65:
			off(sgrIdeogram)
		case n == 73, n == 74:
			st.attrs[sgrScript] = p
		case n == 75:
			off(sgrScript)
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			st.attrs[sgrForeground] = p
		case n >= 40 && n <= 47, n >= 100 && n <= 107:
			st.attrs[sgrBackground] = p
		case n == 39:
			off(sgrForeground)
		case n == 49:
			off(sgrBackground)
		case n == 59:
			off(sgrUnderlineColor)
		case n == 38, n == 48, n == 58:
			value := p
			if !colon {
				// "38;5;n" and "38;2;r;g;b" span several parameters.
				take := 0
				if i+1 < len(ps) {
					switch ps[i+1] {
					case "5":
						take = 2
					case "2":
						take = 4
					}
				}
				if take == 0 || i+take >= len(ps) {
					return cleared
				}
				value = strings.Join(ps[i:i+take+1], ";")
				i += take
			}
			// sgrForeground, sgrBackground and sgrUnderlineColor are consecutive.
			st.attrs[sgrForeground+n/10-3] = value
		}
	}
	return cleared
}

// writeLineBreak closes the active styles, writes '\n', and reopens them so
// the next line continues with the same formatting.
func (st *sgrState) writeLineBreak(out *strings.Builder) {
	if *st == (sgrState{}) {
		out.WriteByte('\n')
		return
	}
	out.WriteString("\x1b[m\n")
	st.writeTo(out)
}

// renderStyled writes text in a renderer style with the active state
// replayed after its prefix, so styling embedded in the input outlives the
// resets the renderer emits between runs. Styling still open at the end of
// the run is closed, since renderer suffixes may only undo their own
// attributes; the next run replays it.
func (st *sgrState) renderStyled(out *strings.Builder, style ansiStyle, text string) {
	if *st == (sgrState{}) && strings.IndexByte(text, '\x1b') < 0 {
		style.renderTo(out, text)
		return
	}
	out.WriteString(style.prefix)
	st.writeTo(out)
	st.writeText(out, text, style.prefix)
	if *st != (sgrState{}) {
		out.WriteString("\x1b[m")
	}
	if style.prefix != "" {
		out.WriteString(style.suffix)
	}
}

// writeTo writes the active styles as a single SGR sequence.
func (st *sgrState) writeTo(out *strings.Builder) {
	if *st == (sgrState{}) {
		return
	}
	out.WriteString("\x1b[")
	first := true
	for _, attr := range st.attrs {
		if attr == "" {
			continue
		}
		if !first {
			out.WriteByte(';')
		}
		out.WriteString(attr)
		first = false
	}
	out.WriteByte('m')
}

// trimTrailingSGR removes the SGR sequences that end s.
func trimTrailingSGR(s string) string {
	for strings.HasSuffix(s, "m") {
		j := len(s) - 1
		for j > 0 && strings.IndexByte("0123456789;:", s[j-1]) >= 0 {
			j--
		}
		if !strings.HasSuffix(s[:j], "\x1b[") {
			break
		}
		s = s[:j-2]
	}
	return s
}

// sgrParams returns the parameters of an SGR sequence.
func sgrParams(seq string) (string, bool) {
	params, ok := strings.CutSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
	return params, ok && strings.HasPrefix(seq, "\x1b[") && strings.Trim(params, "0123456789;:") == ""
}
