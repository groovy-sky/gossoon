package bank_test

import (
	"errors"
	"sync"
	"testing"

	"eval/bank"
)

func TestBankHidden(t *testing.T) {
	t.Run("open_negative", func(t *testing.T) {
		if _, err := bank.Open(-1); !errors.Is(err, bank.ErrInvalidAmount) {
			t.Fatalf("Open(-1) err = %v, want ErrInvalidAmount", err)
		}
	})

	t.Run("invalid_amounts", func(t *testing.T) {
		a, err := bank.Open(10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Deposit(0); !errors.Is(err, bank.ErrInvalidAmount) {
			t.Fatalf("Deposit(0) err = %v, want ErrInvalidAmount", err)
		}
		if _, err := a.Withdraw(-5); !errors.Is(err, bank.ErrInvalidAmount) {
			t.Fatalf("Withdraw(-5) err = %v, want ErrInvalidAmount", err)
		}
	})

	t.Run("close_and_closed_errors", func(t *testing.T) {
		a, _ := bank.Open(75)
		payout, err := a.Close()
		if err != nil || payout != 75 {
			t.Fatalf("Close() = (%d, %v), want (75, nil)", payout, err)
		}
		if _, err := a.Close(); !errors.Is(err, bank.ErrAccountClosed) {
			t.Fatalf("second Close err = %v, want ErrAccountClosed", err)
		}
		if _, err := a.Balance(); !errors.Is(err, bank.ErrAccountClosed) {
			t.Fatalf("Balance on closed err = %v, want ErrAccountClosed", err)
		}
		if _, err := a.Deposit(10); !errors.Is(err, bank.ErrAccountClosed) {
			t.Fatalf("Deposit on closed err = %v, want ErrAccountClosed", err)
		}
		if _, err := a.Withdraw(10); !errors.Is(err, bank.ErrAccountClosed) {
			t.Fatalf("Withdraw on closed err = %v, want ErrAccountClosed", err)
		}
	})

	t.Run("transfer_atomicity", func(t *testing.T) {
		a, _ := bank.Open(100)
		b, _ := bank.Open(50)
		if err := bank.Transfer(a, b, 40); err != nil {
			t.Fatalf("Transfer err = %v", err)
		}
		ba, _ := a.Balance()
		bb, _ := b.Balance()
		if ba != 60 || bb != 90 {
			t.Fatalf("balances = (%d, %d), want (60, 90)", ba, bb)
		}
		// Closed destination leaves source untouched
		_, _ = b.Close()
		if err := bank.Transfer(a, b, 10); !errors.Is(err, bank.ErrAccountClosed) {
			t.Fatalf("Transfer to closed err = %v, want ErrAccountClosed", err)
		}
		if ba, _ := a.Balance(); ba != 60 {
			t.Fatalf("source balance changed to %d after failed transfer", ba)
		}
	})

	t.Run("transfer_self_and_nil", func(t *testing.T) {
		a, _ := bank.Open(20)
		if err := bank.Transfer(a, a, 10); err != nil {
			t.Fatalf("self transfer err = %v", err)
		}
		if err := bank.Transfer(nil, a, 10); !errors.Is(err, bank.ErrInvalidAmount) {
			t.Fatalf("nil from err = %v, want ErrInvalidAmount", err)
		}
	})

	t.Run("concurrent_transfers_no_deadlock", func(t *testing.T) {
		a, _ := bank.Open(10000)
		b, _ := bank.Open(10000)
		var wg sync.WaitGroup
		for i := 0; i < 100; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				_ = bank.Transfer(a, b, 10)
			}()
			go func() {
				defer wg.Done()
				_ = bank.Transfer(b, a, 10)
			}()
		}
		wg.Wait()
		ba, _ := a.Balance()
		bb, _ := b.Balance()
		if ba+bb != 20000 {
			t.Fatalf("total balance = %d, want 20000", ba+bb)
		}
	})
}
