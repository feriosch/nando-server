package utils

import (
	"fmt"
	"math"

	"github.com/samber/mo"
)

// maxAmount is far above any the Owner has, and far below where int64 centavos overflow.
const maxAmount = 1e12

// ToMinor is amount in currency's minor unit, refusing yen with decimals and pesos past centavos.
func ToMinor(currency string, amount float64) mo.Result[int64] {
	if math.Abs(amount) > maxAmount || math.IsNaN(amount) {
		return mo.Err[int64](Refusal{Message: fmt.Sprintf("%v is too large to be an amount: check it was read right", amount)})
	}
	if currency == "JPY" {
		if amount != math.Trunc(amount) {
			return mo.Err[int64](Refusal{Message: fmt.Sprintf("%v isn't whole yen", amount)})
		}
		return mo.Ok(int64(amount))
	}
	centavos := math.Round(amount * 100)
	if math.Abs(centavos-amount*100) > 1e-6 {
		return mo.Err[int64](Refusal{Message: fmt.Sprintf("%v has more than 2 decimals: pesos go to centavos", amount)})
	}
	return mo.Ok(int64(centavos))
}

func FromMinor(currency string, minor int64) float64 {
	if currency == "JPY" {
		return float64(minor)
	}
	return float64(minor) / 100
}
