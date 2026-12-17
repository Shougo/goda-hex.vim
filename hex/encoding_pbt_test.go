package hex

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// intRange is the range of an integer of size bytes.
func intRange(size int, signed bool) (lo, hi *big.Int) {
	bits := uint(8 * size)
	if signed {
		half := new(big.Int).Lsh(big.NewInt(1), bits-1)
		return new(big.Int).Neg(half), half.Sub(half, big.NewInt(1))
	}
	return big.NewInt(0), new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(1))
}

// intIn is an integer from lo to hi: an end, 0 or -1 when in it, or one of
// random bytes.
func intIn(t *pbt.T, size int, lo, hi *big.Int) *big.Int {
	raw := pbt.BytesN(size, size).Draw(t, "bytes")
	n := new(big.Int).Add(lo, new(big.Int).SetBytes(raw)) // lo + 0 .. 2^bits-1
	edges := []*big.Int{lo, hi, n}
	if lo.Sign() <= 0 {
		edges = append(edges, big.NewInt(0))
	}
	if lo.Sign() < 0 {
		edges = append(edges, big.NewInt(-1))
	}
	return pbt.SampledFrom(edges).Draw(t, "n")
}

// An integer of size bytes (1 to 32), signed or not, little endian or big,
// is read as it was written; one out of its range is an error.
func TestPBTIntBytes(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		size := pbt.IntRange(1, 32).Draw(t, "size")
		signed := pbt.Bool().Draw(t, "signed")
		little := pbt.Bool().Draw(t, "little")
		lo, hi := intRange(size, signed)
		n := intIn(t, size, lo, hi)

		b, err := IntBytes(n, size, little, signed)
		if err != nil {
			t.Fatalf("IntBytes(%s): %v", n, err)
		}
		if len(b) != size {
			t.Fatalf("IntBytes(%s) = % x: %d bytes", n, b, len(b))
		}
		got, err := Int(b, size, little, signed)
		if err != nil {
			t.Fatalf("Int(% x): %v", b, err)
		}
		if got.Cmp(n) != 0 {
			t.Fatalf("Int(IntBytes(%s) = % x) = %s", n, b, got)
		}
		// The other order is the bytes reversed.
		other, err := IntBytes(n, size, !little, signed)
		if err != nil || !slices.Equal(other, reversed(b)) {
			t.Fatalf("IntBytes(%s) little %v = % x, %v; the other % x", n, !little, other, err, b)
		}

		// Out of the range, by 1 to 2^bits.
		k := new(big.Int).Add(new(big.Int).SetBytes(pbt.BytesN(size, size).Draw(t, "past")), big.NewInt(1))
		out := new(big.Int).Add(hi, k)
		if pbt.Bool().Draw(t, "below") {
			out = new(big.Int).Sub(lo, k)
		}
		if b, err := IntBytes(out, size, little, signed); err == nil {
			t.Fatalf("IntBytes(%s, %d, signed %v) = % x, want an error (%s..%s)", out, size, signed, b, lo, hi)
		}
	})
}

func reversed(b []byte) []byte {
	r := slices.Clone(b)
	slices.Reverse(r)
	return r
}

// floatGen is a float64 of any bits (NaNs with their payloads, infinities,
// subnormals), one of a float32, or a value at an edge.
func floatGen() pbt.Gen[float64] {
	return pbt.Frequency(
		pbt.W(4, pbt.Map(pbt.Uint64(), math.Float64frombits)),
		pbt.W(2, pbt.Map(pbt.Uint32(), func(u uint32) float64 { return float64(math.Float32frombits(u)) })),
		pbt.W(1, pbt.SampledFrom([]float64{
			0, math.Copysign(0, -1), 1, -1, math.Inf(1), math.Inf(-1), math.NaN(),
			math.MaxFloat64, math.SmallestNonzeroFloat64, math.MaxFloat32, math.SmallestNonzeroFloat32,
			math.MaxFloat32 * 2, math.SmallestNonzeroFloat32 / 2,
		})),
	)
}

// A float of size 8 is read with the bits written; one of size 4 is the
// value as a float32. NaNs are compared by their bits.
func TestPBTFloatBytes(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		f := floatGen().Draw(t, "f")
		size := pbt.SampledFrom([]int{4, 8}).Draw(t, "size")
		little := pbt.Bool().Draw(t, "little")

		b, err := FloatBytes(f, size, little)
		if err != nil || len(b) != size {
			t.Fatalf("FloatBytes(%v, %d) = % x, %v", f, size, b, err)
		}
		got, err := Float(b, size, little)
		if err != nil {
			t.Fatalf("Float(% x): %v", b, err)
		}
		want := f
		if size == 4 {
			want = float64(float32(f))
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("Float(FloatBytes(%v (%#x), %d) = % x) = %v (%#x), want %v (%#x)",
				f, math.Float64bits(f), size, b, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	})
}

// patternGen is a pattern of Search: bytes, -1 for any byte.
func patternGen(minLen int) pbt.Gen[[]int] {
	return pbt.SliceOfN(pbt.Frequency(
		pbt.W(4, pbt.IntRange(0, 255)),
		pbt.W(1, pbt.Just(-1)),
	), minLen, 16)
}

// The bytes as a pattern are those bytes again; a pattern with any byte
// has no exact bytes.
func TestPBTPatternExact(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		data := pbt.BytesN(0, 16).Draw(t, "data")
		got, ok := Exact(Pattern(data))
		if !ok || !slices.Equal(got, data) {
			t.Fatalf("Exact(Pattern(% x)) = % x, %v", data, got, ok)
		}

		p := patternGen(0).Draw(t, "pattern")
		got, ok = Exact(p)
		if wild := slices.Contains(p, -1); ok == wild {
			t.Fatalf("Exact(%v) = % x, %v", p, got, ok)
		}
		if ok && !slices.Equal(Pattern(got), p) {
			t.Fatalf("Pattern(Exact(%v)) = %v", p, Pattern(got))
		}
	})
}

// A pattern written in hexadecimal ("??" for any byte, in either case,
// with blanks between the bytes or none) is read back; an odd number of
// digits is not one.
func TestPBTParseHex(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		p := patternGen(1).Draw(t, "pattern")
		var sb strings.Builder
		for i, v := range p {
			if i > 0 {
				sb.WriteString(pbt.SampledFrom([]string{"", " ", "  ", "\t"}).Draw(t, "sep"))
			}
			switch {
			case v < 0:
				sb.WriteString("??")
			case pbt.Bool().Draw(t, "upper"):
				fmt.Fprintf(&sb, "%02X", v)
			default:
				fmt.Fprintf(&sb, "%02x", v)
			}
		}
		s := sb.String()
		if got := ParseHex(s); !slices.Equal(got, p) {
			t.Fatalf("ParseHex(%q) = %v, want %v", s, got, p)
		}
		if odd := s + pbt.SampledFrom([]string{"0", "f", "?"}).Draw(t, "odd"); ParseHex(odd) != nil {
			t.Fatalf("ParseHex(%q) = %v, want nil", odd, ParseHex(odd))
		}
	})
}
