// Package qr constructs immutable logical QR matrices with explicit mode,
// correction, mask, ECI, FNC1 and structured-append controls. Encode is the single
// symbol entry point; EncodeStructured delegates bounded splitting to unixdj/qr
// v0.8.2. Calls borrow inputs synchronously and own no decoder/device lifecycle.
// The profile targets ISO/IEC 18004:2024 edition 4, not complete licensed clauses or
// hardware certification; see BARCODE-DEC-006 and specification/evidence.tsv.
package qr

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/faustbrian/go-barcode/v2/barcode"
	"github.com/faustbrian/go-barcode/v2/gs1"
	unixcoding "github.com/unixdj/qr/coding"
	unixsplit "github.com/unixdj/qr/split"
)

const (
	defaultQuietZone = 4
	maxPayloadBytes  = 4096
)

var (
	// ErrInvalidInput reports invalid QR payloads and option combinations.
	ErrInvalidInput = errors.New("qr: invalid input")
	// ErrUnsupported reports a valid QR feature unavailable to the encoder.
	ErrUnsupported = errors.New("qr: unsupported option")
)

// Mode selects a QR data encoding mode.
type Mode uint8

const (
	// Auto chooses an optimized mix of supported QR modes.
	Auto Mode = iota
	// Numeric forces numeric mode.
	Numeric
	// Alphanumeric forces QR alphanumeric mode.
	Alphanumeric
	// Byte forces byte mode.
	Byte
	// Kanji forces QR Kanji mode.
	Kanji
)

// ErrorCorrection selects a QR Reed-Solomon correction level.
type ErrorCorrection uint8

const (
	// DefaultErrorCorrection selects Medium correction.
	DefaultErrorCorrection ErrorCorrection = iota
	// Low selects about seven percent correction.
	Low
	// Medium selects about fifteen percent correction.
	Medium
	// Quartile selects about twenty-five percent correction.
	Quartile
	// High selects about thirty percent correction.
	High
)

// FNC1Mode selects QR FNC1 interpretation.
type FNC1Mode uint8

const (
	// FNC1None disables FNC1 headers.
	FNC1None FNC1Mode = iota
	// FNC1First selects first-position GS1 FNC1.
	FNC1First
	// FNC1Second selects second-position FNC1.
	FNC1Second
)

// StructuredAppend identifies one symbol in a sequence of 2 through 16 QR
// symbols. Encode writes an explicit header; EncodeStructured computes splitting
// and parity. Decoding/assembling a sequence is a separate consumer responsibility.
type StructuredAppend struct {
	// Index is the zero-based part index and must be less than Total.
	// Encode validates the original integer before four-bit header packing.
	Index int
	// Total is the declared part count, from 2 through 16.
	Total int
	// Parity is the caller-provided XOR sequence parity for an explicit header;
	// Encode does not compute it for the other parts.
	Parity byte
}

// Options controls QR mode, correction, layout, ECI, FNC1, and sequencing.
type Options struct {
	// Mode selects automatic segmentation (zero) or a forced data repertoire.
	// Numeric requires ASCII digits; Alphanumeric uses the QR uppercase alphabet;
	// Kanji requires valid UTF-8 and compatible Shift-JIS handling.
	Mode Mode
	// ErrorCorrection selects the QR level; zero resolves to Medium.
	// Nominal recovery percentages are not promises about arbitrary image damage.
	ErrorCorrection ErrorCorrection
	// Version is zero for automatic capacity selection, otherwise 1..40.
	Version int
	// Mask selects a fixed pattern when nonzero or MaskSet; otherwise the lowest
	// penalty wins, with earlier mask winning ties. Valid fixed masks are 0..7.
	Mask int
	// MaskSet explicitly forces mask 0, distinguishing it from automatic selection.
	MaskSet bool
	// QuietZone is zero for 4 modules, otherwise 4..256; included in Logical.Matrix.
	QuietZone int
	// ECI is zero for no explicit header, otherwise a QR assignment below 1000000.
	// Automatic input treats no-ECI data as ASCII; assignments 3/20/26 select Latin-1,
	// Shift-JIS/UTF-8 handling. Other assignments are controls, not general transcoding.
	ECI int
	// FNC1 selects absent, first-position GS1 validation, or second-position control.
	FNC1 FNC1Mode
	// FNC1ApplicationIndicator supplies the byte for second-position FNC1.
	FNC1ApplicationIndicator byte
	// StructuredAppend supplies an optional explicit header, copied into output
	// metadata. It does not request automatic splitting or other-part validation.
	StructuredAppend *StructuredAppend
}

// Symbol combines the immutable logical matrix with QR-specific metadata.
type Symbol struct {
	logical                  barcode.Symbol
	mode                     Mode
	errorCorrection          ErrorCorrection
	version                  int
	mask                     int
	eci                      int
	fnc1                     FNC1Mode
	fnc1ApplicationIndicator byte
	structuredAppend         *StructuredAppend
}

// Logical returns the immutable format-neutral symbol.
func (symbol Symbol) Logical() barcode.Symbol { return symbol.logical }

// Mode returns the effective QR data mode.
func (symbol Symbol) Mode() Mode { return symbol.mode }

// ErrorCorrection returns the effective correction level.
func (symbol Symbol) ErrorCorrection() ErrorCorrection { return symbol.errorCorrection }

// Version returns the QR version from 1 through 40.
func (symbol Symbol) Version() int { return symbol.version }

// Mask returns the selected mask pattern from 0 through 7.
func (symbol Symbol) Mask() int { return symbol.mask }

// ECI returns the requested ECI assignment, or zero when absent.
func (symbol Symbol) ECI() int { return symbol.eci }

// FNC1 returns the requested FNC1 mode.
func (symbol Symbol) FNC1() FNC1Mode { return symbol.fnc1 }

// FNC1ApplicationIndicator returns the second-position application indicator.
func (symbol Symbol) FNC1ApplicationIndicator() byte {
	return symbol.fnc1ApplicationIndicator
}

// StructuredAppend returns the sequence header when present.
func (symbol Symbol) StructuredAppend() (StructuredAppend, bool) {
	if symbol.structuredAppend == nil {
		return StructuredAppend{}, false
	}

	return *symbol.structuredAppend, true
}

// Encode returns an exact logical QR matrix including its quiet zone for a
// nonempty payload of at most 4096 bytes. It borrows input only during the call
// and returns copied logical values. Automatic mode optimizes selected peer
// segments; explicit controls can select the extended path. Errors classify
// invalid input or unsupported ECI and may wrap peer/GS1 causes. No hardware
// readability, arbitrary-damage or full licensed-standard conformance is implied.
func Encode(payload []byte, options Options) (Symbol, error) {
	quietZone, maskSet, err := validateOptions(payload, options)
	if err != nil {
		return Symbol{}, err
	}
	if options.FNC1 == FNC1First {
		if _, err := gs1.ParseRaw(string(payload), gs1.ParseLimits{MaxInputBytes: maxPayloadBytes}); err != nil {
			return Symbol{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
		}
	}
	if err := validateMode(payload, options.Mode); err != nil {
		return Symbol{}, err
	}
	if options.Mode == Kanji && options.ECI != 0 && options.ECI != unixsplit.ShiftJISECI {
		return Symbol{}, ErrInvalidInput
	}
	if options.Mode == Auto && options.StructuredAppend == nil {
		return encodeOptimized(payload, options, quietZone, maskSet)
	}

	return encodeExtended(payload, options, quietZone, maskSet)
}

// EncodeStructured splits an oversized automatic-mode payload across two to
// sixteen QR symbols within the same 4096-byte input bound. Payloads that encode
// in one symbol return a single Symbol without a sequence header. Otherwise Auto
// mode is required, an explicit header is forbidden, and the peer computes split
// parts and XOR parity. Logical.Payload contains each data part, not control bytes.
// The function does not assemble decoded parts or exceed a forced version silently.
func EncodeStructured(payload []byte, options Options) ([]Symbol, error) {
	if options.StructuredAppend != nil {
		return nil, ErrInvalidInput
	}
	quietZone, maskSet, validationErr := validateOptions(payload, options)
	if validationErr != nil {
		return nil, validationErr
	}
	if symbol, err := Encode(payload, options); err == nil {
		return []Symbol{symbol}, nil
	}
	if options.Mode != Auto {
		return nil, ErrInvalidInput
	}
	level := options.ErrorCorrection
	if level == DefaultErrorCorrection {
		level = Medium
	}
	text, charset, eci, err := splitInput(payload, options.ECI)
	if err != nil {
		return nil, err
	}
	var data unixsplit.Data
	switch options.FNC1 {
	case FNC1None:
		data = unixsplit.Text(text, charset, eci)
	case FNC1First:
		if _, parseErr := gs1.ParseRaw(string(payload), gs1.ParseLimits{MaxInputBytes: maxPayloadBytes}); parseErr != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidInput, parseErr)
		}
		data = unixsplit.FNC1Text(text, charset, eci, math.MinInt)
	case FNC1Second:
		data = unixsplit.FNC1Text(text, charset, eci, int(options.FNC1ApplicationIndicator))
	}
	version := options.Version
	if version == 0 {
		version = 1
	}
	var parts [][]unixcoding.Segment
	for _, candidate := range candidateVersions() {
		if candidate >= version {
			parts, err = unixsplit.SplitMulti(data, unixcoding.Version(candidate), codingLevel(level))
			if err == nil || options.Version != 0 {
				version = candidate
				break
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}

	symbols := make([]Symbol, len(parts))
	for index, part := range parts {
		code, mask, _ := encodeSegments(part, version, level, options.Mask, maskSet)
		matrix := logicalCodingMatrix(code, quietZone)
		partPayload := structuredPayload(part)
		logical, _ := barcode.NewSymbol(barcode.SymbolOptions{
			Format: barcode.QRCode, Payload: partPayload, Matrix: matrix,
		})
		headerBytes := []byte(part[0].Text)
		header := &StructuredAppend{
			Index: int(headerBytes[0] >> 4), Total: int(headerBytes[0]&0x0f) + 1,
			Parity: headerBytes[1],
		}
		symbols[index] = Symbol{
			logical: logical, mode: optimizedMode(part), errorCorrection: level,
			version: version, mask: mask, eci: options.ECI, fnc1: options.FNC1,
			fnc1ApplicationIndicator: options.FNC1ApplicationIndicator,
			structuredAppend:         header,
		}
	}

	return symbols, nil
}

func structuredPayload(segments []unixcoding.Segment) []byte {
	var payload []byte
	for _, segment := range segments {
		if segment.Mode < unixcoding.ECI {
			payload = append(payload, segment.Text...)
		}
	}

	return payload
}

func encodeOptimized(payload []byte, options Options, quietZone int, maskSet bool) (Symbol, error) {
	level := options.ErrorCorrection
	if level == DefaultErrorCorrection {
		level = Medium
	}
	text, charset, eci, err := splitInput(payload, options.ECI)
	if err != nil {
		return Symbol{}, err
	}
	var data unixsplit.Data
	switch options.FNC1 {
	case FNC1None:
		data = unixsplit.Text(text, charset, eci)
	case FNC1First:
		data = unixsplit.FNC1Text(text, charset, eci, math.MinInt)
	case FNC1Second:
		data = unixsplit.FNC1Text(text, charset, eci, int(options.FNC1ApplicationIndicator))
	}
	segments, minimumVersion, err := unixsplit.Split(data, codingLevel(level), unixsplit.QR)
	if err != nil {
		return Symbol{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	version := int(minimumVersion)
	if options.Version != 0 {
		if options.Version < version {
			return Symbol{}, ErrInvalidInput
		}
		version = options.Version
	}
	// Split fits the segments to the minimum version's size class. A forced
	// larger version can use a wider size class whose character counts no
	// longer fit, so encoding at the forced version can still fail.
	code, mask, err := encodeSegments(segments, version, level, options.Mask, maskSet)
	if err != nil {
		return Symbol{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	matrix := logicalCodingMatrix(code, quietZone)
	logical, _ := barcode.NewSymbol(barcode.SymbolOptions{
		Format: barcode.QRCode, Payload: payload, Matrix: matrix,
	})

	return Symbol{
		logical: logical, mode: optimizedMode(segments), errorCorrection: level,
		version: version, mask: mask, eci: options.ECI, fnc1: options.FNC1,
		fnc1ApplicationIndicator: options.FNC1ApplicationIndicator,
	}, nil
}

func splitInput(payload []byte, assignment int) (string, unixsplit.Charset, int, error) {
	if assignment == 0 {
		for _, value := range payload {
			if value >= 128 {
				return "", nil, 0, ErrInvalidInput
			}
		}
		return string(payload), unixsplit.ASCIICompat, -1, nil
	}
	if _, err := encodeECI(assignment); err != nil {
		return "", nil, 0, err
	}
	switch assignment {
	case unixsplit.Latin1ECI:
		runes := make([]rune, len(payload))
		for index, value := range payload {
			runes[index] = rune(value)
		}
		return string(runes), unixsplit.UTF8AsLatin1, assignment, nil
	case unixsplit.ShiftJISECI:
		if !utf8.Valid(payload) {
			return "", nil, 0, ErrInvalidInput
		}
		return string(payload), unixsplit.ShiftJIS, assignment, nil
	case unixsplit.UTF8ECI:
		if !utf8.Valid(payload) {
			return "", nil, 0, ErrInvalidInput
		}
		return string(payload), unixsplit.UTF8, assignment, nil
	default:
		return string(payload), unixsplit.ASCIICompat, assignment, nil
	}
}

func optimizedMode(segments []unixcoding.Segment) Mode {
	mode, set := Auto, false
	for _, segment := range segments {
		current, relevant := segmentMode(segment.Mode)
		if relevant {
			if set && mode != current {
				return Auto
			}
			mode, set = current, true
		}
	}
	if !set {
		return Auto
	}

	return mode
}

func segmentMode(mode unixcoding.Mode) (Mode, bool) {
	switch mode {
	case unixcoding.Numeric:
		return Numeric, true
	case unixcoding.Alphanumeric, unixcoding.FNC1Alpha:
		return Alphanumeric, true
	case unixcoding.Kanji, unixcoding.ShiftJISKanji:
		return Kanji, true
	case unixcoding.Byte, unixcoding.Latin1:
		return Byte, true
	case unixcoding.ECI, unixcoding.StructAppend, unixcoding.FNC1First, unixcoding.FNC1Second:
		return Auto, false
	default:
		return Auto, false
	}
}

func encodeExtended(payload []byte, options Options, quietZone int, maskSet bool) (Symbol, error) {
	level := options.ErrorCorrection
	if level == DefaultErrorCorrection {
		level = Medium
	}
	segments := extendedSegments(payload, options)

	version := options.Version
	if version == 0 {
		version = 1
	}
	var code *unixcoding.Code
	var mask int
	var err error
	for _, candidate := range candidateVersions() {
		if candidate >= version {
			code, mask, err = encodeSegments(segments, candidate, level, options.Mask, maskSet)
			if err == nil || options.Version != 0 {
				version = candidate
				break
			}
		}
	}
	if err != nil {
		return Symbol{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	matrix := logicalCodingMatrix(code, quietZone)
	logical, _ := barcode.NewSymbol(barcode.SymbolOptions{
		Format: barcode.QRCode, Payload: payload, Matrix: matrix,
	})
	var header *StructuredAppend
	if options.StructuredAppend != nil {
		headerCopy := *options.StructuredAppend
		header = &headerCopy
	}

	return Symbol{
		logical: logical, mode: options.Mode, errorCorrection: level,
		version: version, mask: mask, eci: options.ECI, fnc1: options.FNC1,
		fnc1ApplicationIndicator: options.FNC1ApplicationIndicator,
		structuredAppend:         header,
	}, nil
}

func candidateVersions() [40]int {
	return [40]int{
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
		11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
		21, 22, 23, 24, 25, 26, 27, 28, 29, 30,
		31, 32, 33, 34, 35, 36, 37, 38, 39, 40,
	}
}

func extendedSegments(payload []byte, options Options) []unixcoding.Segment {
	segments := make([]unixcoding.Segment, 0, 4)
	if options.StructuredAppend != nil {
		headerBytes := structuredAppendBytes(*options.StructuredAppend)
		segments = append(segments, unixcoding.Segment{Mode: unixcoding.StructAppend, Text: string(headerBytes[:])})
	}
	if options.FNC1 == FNC1First {
		segments = append(segments, unixcoding.Segment{Mode: unixcoding.FNC1First})
	}
	if options.FNC1 == FNC1Second {
		segments = append(segments, unixcoding.Segment{
			Mode: unixcoding.FNC1Second,
			Text: string([]byte{options.FNC1ApplicationIndicator}),
		})
	}
	if options.ECI != 0 {
		eci, _ := encodeECI(options.ECI)
		segments = append(segments, unixcoding.Segment{Mode: unixcoding.ECI, Text: eci})
	}
	segments = append(segments, unixcoding.Segment{Mode: codingMode(options.Mode), Text: string(payload)})

	return segments
}

// structuredAppendBytes packs caller-supplied sequence metadata into two bytes.
// validateOptions bounds the original index below Total (2..16) before packing.
func structuredAppendBytes(header StructuredAppend) [2]byte {
	// #nosec G115 -- index and total were bounded to four-bit fields.
	return [2]byte{byte(header.Index<<4 | (header.Total - 1)), header.Parity}
}

// encodeSegments counts data capacity before parity, then evaluates all eight
// masks unless fixed. Strictly lower penalty replaces the winner, making ties
// deterministic; qr_internal_test.go protects capacity and ECI bit-width edges.
func encodeSegments(segments []unixcoding.Segment, version int, level ErrorCorrection, requestedMask int, maskSet bool) (*unixcoding.Code, int, error) {
	v, l := unixcoding.Version(version), codingLevel(level)
	plan, err := unixcoding.NewPlan(v, l)
	if err != nil {
		return nil, 0, err
	}
	bits := unixcoding.NewBits(v, l)
	for _, segment := range segments {
		if err := segment.Encode(bits, v.SizeClass()); err != nil {
			return nil, 0, err
		}
	}
	if bits.Bits() > plan.DataBits {
		return nil, 0, fmt.Errorf("payload requires %d bits; version has %d", bits.Bits(), plan.DataBits)
	}
	bits.AddCheckBytes(v, l)
	stream := bits.Permute(v, l)
	data := make([]byte, plan.Size*((plan.Size+7)/8))
	plan.Serialise(data, stream)

	bestMask, bestPenalty := 0, int(^uint(0)>>1)
	best := make([]byte, len(data))
	first, last := 0, 7
	if maskSet {
		first, last = requestedMask, requestedMask
	}
	for candidate := first; candidate <= last; candidate++ {
		bitmap := make([]byte, len(data))
		for index := range bitmap {
			bitmap[index] = data[index] ^ plan.Pattern[candidate][index]
		}
		code := &unixcoding.Code{Bitmap: bitmap, Size: plan.Size, Stride: (plan.Size + 7) / 8}
		if penalty := code.Penalty(); cmp.Compare(penalty, bestPenalty) == -1 {
			bestPenalty, bestMask, best = penalty, candidate, bitmap
		}
	}

	return &unixcoding.Code{Bitmap: best, Size: plan.Size, Stride: (plan.Size + 7) / 8}, bestMask, nil
}

func codingMode(mode Mode) unixcoding.Mode {
	switch mode {
	case Auto, Byte:
		return unixcoding.Byte
	case Numeric:
		return unixcoding.Numeric
	case Alphanumeric:
		return unixcoding.Alphanumeric
	case Kanji:
		return unixcoding.Kanji
	}
	return unixcoding.Byte
}

func codingLevel(level ErrorCorrection) unixcoding.Level {
	switch level {
	case DefaultErrorCorrection, Medium:
		return unixcoding.M
	case Low:
		return unixcoding.L
	case Quartile:
		return unixcoding.Q
	case High:
		return unixcoding.H
	}
	return unixcoding.M
}

func encodeECI(assignment int) (string, error) {
	switch {
	case assignment < 0 || assignment >= 1_000_000:
		return "", ErrUnsupported
	case assignment < 128:
		return string([]byte{byte(assignment)}), nil
	case assignment < 16_384:
		// #nosec G115 -- the branch bounds the assignment to two ECI bytes.
		return string([]byte{byte(assignment>>8) | 0x80, byte(assignment)}), nil
	default:
		// #nosec G115 -- validation bounds the assignment to three ECI bytes.
		return string([]byte{byte(assignment>>16) | 0xc0, byte(assignment >> 8), byte(assignment)}), nil
	}
}

func logicalCodingMatrix(source *unixcoding.Code, quietZone int) barcode.Matrix {
	width := source.Size + 2*quietZone //nolint:nilaway // EncodeStructured passes parts that SplitMulti fitted to that exact version; the other callers check the encodeSegments error.
	modules := make([]bool, width*width)
	for y := range source.Size {
		for x := range source.Size {
			modules[(y+quietZone)*width+x+quietZone] = source.Black(x, y)
		}
	}
	matrix, _ := barcode.NewMatrix(width, width, modules)

	return matrix
}

func validateOptions(payload []byte, options Options) (int, bool, error) {
	if len(payload) == 0 {
		return 0, false, ErrInvalidInput
	}
	if len(payload) > maxPayloadBytes {
		return 0, false, ErrInvalidInput
	}
	if options.Mode > Kanji {
		return 0, false, ErrInvalidInput
	}
	if options.ErrorCorrection > High {
		return 0, false, ErrInvalidInput
	}
	if options.Version < 0 {
		return 0, false, ErrInvalidInput
	}
	if options.Version > 40 {
		return 0, false, ErrInvalidInput
	}
	if options.QuietZone < 0 {
		return 0, false, ErrInvalidInput
	}
	if options.FNC1 > FNC1Second {
		return 0, false, ErrInvalidInput
	}
	if options.StructuredAppend != nil {
		if options.StructuredAppend.Total < 2 {
			return 0, false, ErrInvalidInput
		}
		if options.StructuredAppend.Total > 16 {
			return 0, false, ErrInvalidInput
		}
		if options.StructuredAppend.Index < 0 || options.StructuredAppend.Index >= options.StructuredAppend.Total {
			return 0, false, ErrInvalidInput
		}
	}
	maskSet := options.MaskSet || options.Mask != 0
	if maskSet {
		if options.Mask < 0 {
			return 0, false, ErrInvalidInput
		}
		if options.Mask > 7 {
			return 0, false, ErrInvalidInput
		}
	}
	quietZone := options.QuietZone
	if quietZone == 0 {
		quietZone = defaultQuietZone
	}
	if quietZone < defaultQuietZone {
		return 0, false, ErrInvalidInput
	}
	if quietZone > 256 {
		return 0, false, ErrInvalidInput
	}

	return quietZone, maskSet, nil
}

// EncodeGS1 serializes validated elements and adds first-position FNC1.
func EncodeGS1(elements gs1.ElementString, options Options) (Symbol, error) {
	options.FNC1 = FNC1First

	return Encode([]byte(elements.Raw()), options)
}

func validateMode(payload []byte, mode Mode) error {
	switch mode {
	case Auto, Byte:
		return nil
	case Numeric:
		for _, value := range payload {
			if value < '0' || value > '9' {
				return ErrInvalidInput
			}
		}
	case Alphanumeric:
		const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"
		for _, value := range payload {
			if !strings.ContainsRune(alphabet, rune(value)) {
				return ErrInvalidInput
			}
		}
	case Kanji:
		if !utf8.Valid(payload) {
			return ErrInvalidInput
		}
	}

	return nil
}
