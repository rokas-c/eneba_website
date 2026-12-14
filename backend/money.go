package main

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Money holds nonnegative cents. PostgreSQL NUMERIC(10,2) stores major units.
type Money int64

const maxMoney Money = 9_999_999_999

var invalidMoney = errors.New("invalid amount or precision")
var decimalAmount = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,2})?$`)

func parseMoney(s string) (Money, error) {
	if !decimalAmount.MatchString(s) {
		return 0, invalidMoney
	}
	units, fraction, _ := strings.Cut(s, ".")
	cents, err := strconv.ParseInt(units+(fraction + "00")[:2], 10, 64)
	return Money(cents), err
}

func (m Money) decimal() (string, error) {
	if m < 0 || m > maxMoney {
		return "", invalidMoney
	}
	return fmt.Sprintf("%d.%02d", m/100, m%100), nil
}

func (m Money) Value() (driver.Value, error) { return m.decimal() }

func (m *Money) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return invalidMoney
	}
	amount, err := parseMoney(s)
	if err == nil {
		*m = amount
	}
	return err
}

func (m *Money) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return invalidMoney
		}
		return m.Scan(s)
	}
	return m.Scan(data)
}

func (m Money) MarshalJSON() ([]byte, error) {
	s, err := m.decimal()
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// Each checkout line represents one unit. Check before multiplying or adding.
func (m Money) addUnits(price Money, quantity int64) (Money, error) {
	if m < 0 || m > maxMoney || price < 0 || quantity < 1 || price > (maxMoney-m)/Money(quantity) {
		return 0, invalidMoney
	}
	return m + price*Money(quantity), nil
}

// Round a nonnegative amount's 20% bonus to the nearest cent.
func topUpBonus(amount Money) Money { return (amount + 2) / 5 }

// Changes are percentages rounded to one decimal, ties away from zero.
// Prices are bounded by maxMoney, so the scaled difference fits in int64.
func priceChange(current, previous Money) json.Number {
	delta := current - previous
	sign := ""
	if delta < 0 {
		sign = "-"
		delta = -delta
	}
	tenths := (delta*1000 + previous/2) / previous
	if tenths == 0 {
		sign = ""
	}
	return json.Number(fmt.Sprintf("%s%d.%d", sign, tenths/10, tenths%10))
}
