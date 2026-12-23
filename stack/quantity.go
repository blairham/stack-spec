// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"math/big"
	"strings"
)

// quantity is an exact resource amount, so "1" and "1000m" compare equal.
type quantity = *big.Rat

// suffixMultiplier returns the multiplier for a quantity suffix in
// Kubernetes notation, or nil when the suffix is unknown.
func suffixMultiplier(suffix string) *big.Rat {
	pow := func(base, exp int64) *big.Rat {
		return new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(base), big.NewInt(exp), nil))
	}
	switch suffix {
	case "":
		return big.NewRat(1, 1)
	case "m":
		return big.NewRat(1, 1000)
	case "k":
		return pow(10, 3)
	case "M":
		return pow(10, 6)
	case "G":
		return pow(10, 9)
	case "T":
		return pow(10, 12)
	case "P":
		return pow(10, 15)
	case "E":
		return pow(10, 18)
	case "Ki":
		return pow(2, 10)
	case "Mi":
		return pow(2, 20)
	case "Gi":
		return pow(2, 30)
	case "Ti":
		return pow(2, 40)
	case "Pi":
		return pow(2, 50)
	case "Ei":
		return pow(2, 60)
	}
	return nil
}

// parseQuantity parses a non-negative decimal number with an optional
// suffix, such as "250m", "1.5", "512Mi" or "2G". Exponent notation is not
// accepted.
func parseQuantity(s string) (quantity, error) {
	end := strings.IndexFunc(s, func(c rune) bool { return (c < '0' || c > '9') && c != '.' })
	if end < 0 {
		end = len(s)
	}
	num, suffix := s[:end], s[end:]
	if num == "" || strings.Count(num, ".") > 1 || strings.HasPrefix(num, ".") || strings.HasSuffix(num, ".") {
		return nil, Error("stack: not a quantity")
	}
	mult := suffixMultiplier(suffix)
	if mult == nil {
		return nil, Error("stack: not a quantity")
	}
	r, ok := new(big.Rat).SetString(num)
	if !ok {
		return nil, Error("stack: not a quantity")
	}
	return r.Mul(r, mult), nil
}
