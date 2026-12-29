package bank

import (
	"errors"
	"fmt"
)

var (
	ErrAccountClosed     = errors.New("account closed")
	ErrInvalidAmount     = errors.New("invalid amount")
	ErrInsufficientFunds = errors.New("insufficient funds")
)

type OverdraftError struct {
	Balance   int64
	Requested int64
}

func (e *OverdraftError) Error() string {
	return fmt.Sprintf("insufficient funds: balance=%d requested=%d", e.Balance, e.Requested)
}

func (e *OverdraftError) Unwrap() error { return ErrInsufficientFunds }

type Account struct{}

func Open(initial int64) (*Account, error) {
	return nil, errors.New("not implemented")
}

func (a *Account) Balance() (int64, error) {
	return 0, errors.New("not implemented")
}

func (a *Account) Deposit(amount int64) (int64, error) {
	return 0, errors.New("not implemented")
}

func (a *Account) Withdraw(amount int64) (int64, error) {
	return 0, errors.New("not implemented")
}

func (a *Account) Close() (int64, error) {
	return 0, errors.New("not implemented")
}

func Transfer(from, to *Account, amount int64) error {
	return errors.New("not implemented")
}
