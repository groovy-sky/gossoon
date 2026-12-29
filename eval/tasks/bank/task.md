# Task: Bank Account with Sentinel & Typed Errors

Implement a concurrency-safe bank account in `bank.go` (`package bank`) using only the Go standard library.

## Required API

```go
package bank

var (
	ErrAccountClosed     = errors.New("account closed")
	ErrInvalidAmount     = errors.New("invalid amount")
	ErrInsufficientFunds = errors.New("insufficient funds")
)

type OverdraftError struct {
	Balance   int64
	Requested int64
}

func (e *OverdraftError) Error() string
func (e *OverdraftError) Unwrap() error // must return ErrInsufficientFunds

type Account struct { ... }

func Open(initial int64) (*Account, error)
func (a *Account) Balance() (int64, error)
func (a *Account) Deposit(amount int64) (int64, error)
func (a *Account) Withdraw(amount int64) (int64, error)
func (a *Account) Close() (int64, error)
func Transfer(from, to *Account, amount int64) error
```

## Behavior

- Amounts are integer cents (`int64`).
- `Open(initial)` returns an error wrapping `ErrInvalidAmount` if `initial < 0`.
- `Balance()` returns `(balance, nil)`, or `(0, ErrAccountClosed)` if closed.
- `Deposit(amount)` adds `amount` and returns the new balance. Returns `ErrAccountClosed` if closed, or `ErrInvalidAmount` if `amount <= 0`.
- `Withdraw(amount)` subtracts `amount` and returns the new balance. Returns `ErrAccountClosed` if closed, `ErrInvalidAmount` if `amount <= 0`, or `*OverdraftError{Balance, Requested}` (which unwraps to `ErrInsufficientFunds`) if `amount > balance`.
- `Close()` marks the account closed and returns the payout (remaining balance before closing), setting balance to 0. Closing an already-closed account returns `(0, ErrAccountClosed)`.
- `Transfer(from, to, amount)` atomically moves `amount` from `from` to `to` without deadlocking even when `Transfer(a, b, ...)` and `Transfer(b, a, ...)` run concurrently.
  - If `from == nil || to == nil` or `amount <= 0`, return `ErrInvalidAmount`.
  - If `from == to`: return `ErrAccountClosed` if closed, otherwise succeed as a no-op (after validating `amount > 0`).
  - If either account is closed, neither balance changes and `ErrAccountClosed` is returned.
  - If `from` has insufficient funds, neither balance changes and `*OverdraftError` (wrapping `ErrInsufficientFunds`) is returned.
- All operations must be safe for concurrent use (`go test -race`).
