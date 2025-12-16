package api

import (
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	"regexp"
)

// Restrict money syntax before decimal parsing to bound exponent/scale work on
// untrusted input. Outputs and database models still use exact decimals.
type moneyInput struct{ decimal.Decimal }

var moneyPattern = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)

func (m *moneyInput) UnmarshalJSON(raw []byte) error {
	if len(raw) > 21 {
		return errors.New("amount too long")
	}
	text := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
	}
	if !moneyPattern.MatchString(text) {
		return errors.New("amount must be a plain decimal with up to two fractional digits")
	}
	d, err := decimal.NewFromString(text)
	if err != nil {
		return err
	}
	m.Decimal = d
	return nil
}

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	Password    string `json:"-"`
	FullName    string `json:"fullName"`
	PhoneNumber string `json:"phoneNumber"`
	Role        string `json:"role"`
}
type Category struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	UserID *int64 `json:"-"`
}
type Transaction struct {
	ID          int64           `json:"id"`
	UserID      int64           `json:"-"`
	CategoryID  int64           `json:"categoryId"`
	Type        string          `json:"type"`
	Amount      decimal.Decimal `json:"amount" gorm:"type:numeric(18,2)"`
	Date        string          `json:"date" gorm:"type:date"`
	Description string          `json:"description"`
}
type Goal struct {
	ID           int64           `json:"id"`
	UserID       int64           `json:"-"`
	GoalName     string          `json:"goalName"`
	TargetAmount decimal.Decimal `json:"targetAmount" gorm:"type:numeric(18,2)"`
	StartDate    string          `json:"startDate" gorm:"type:date"`
	TargetDate   string          `json:"targetDate" gorm:"type:date"`
}
