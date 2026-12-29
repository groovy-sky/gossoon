package bank_test

import (
	"errors"
	"testing"

	"eval/bank"
)

func TestExampleBank(t *testing.T) {
	a, err := bank.Open(100)
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	if bal, err := a.Deposit(50); err != nil || bal != 150 {
		t.Fatalf("Deposit = (%d, %v), want (150, nil)", bal, err)
	}
	_, err = a.Withdraw(200)
	if !errors.Is(err, bank.ErrInsufficientFunds) {
		t.Fatalf("Withdraw(200) err = %v, want ErrInsufficientFunds", err)
	}
	var od *bank.OverdraftError
	if !errors.As(err, &od) || od.Balance != 150 || od.Requested != 200 {
		t.Fatalf("OverdraftError = %+v, want {150 200}", od)
	}
}
