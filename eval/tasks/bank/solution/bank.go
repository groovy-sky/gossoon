package bank

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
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

func (e *OverdraftError) Unwrap() error {
	return ErrInsufficientFunds
}

var nextAccountID atomic.Uint64

type Account struct {
	id      uint64
	mu      sync.Mutex
	balance int64
	closed  bool
}

func Open(initial int64) (*Account, error) {
	if initial < 0 {
		return nil, fmt.Errorf("%w: initial balance %d", ErrInvalidAmount, initial)
	}
	return &Account{
		id:      nextAccountID.Add(1),
		balance: initial,
	}, nil
}

func (a *Account) Balance() (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return 0, ErrAccountClosed
	}
	return a.balance, nil
}

func (a *Account) Deposit(amount int64) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return 0, ErrAccountClosed
	}
	if amount <= 0 {
		return 0, fmt.Errorf("%w: deposit %d", ErrInvalidAmount, amount)
	}
	a.balance += amount
	return a.balance, nil
}

func (a *Account) Withdraw(amount int64) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return 0, ErrAccountClosed
	}
	if amount <= 0 {
		return 0, fmt.Errorf("%w: withdraw %d", ErrInvalidAmount, amount)
	}
	if amount > a.balance {
		return 0, &OverdraftError{Balance: a.balance, Requested: amount}
	}
	a.balance -= amount
	return a.balance, nil
}

func (a *Account) Close() (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return 0, ErrAccountClosed
	}
	payout := a.balance
	a.balance = 0
	a.closed = true
	return payout, nil
}

func Transfer(from, to *Account, amount int64) error {
	if from == nil || to == nil || amount <= 0 {
		return fmt.Errorf("%w: transfer %d", ErrInvalidAmount, amount)
	}
	if from == to {
		from.mu.Lock()
		defer from.mu.Unlock()
		if from.closed {
			return ErrAccountClosed
		}
		return nil
	}
	first, second := from, to
	if first.id > second.id {
		first, second = second, first
	}
	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()

	if from.closed || to.closed {
		return ErrAccountClosed
	}
	if amount > from.balance {
		return &OverdraftError{Balance: from.balance, Requested: amount}
	}
	from.balance -= amount
	to.balance += amount
	return nil
}
