package verify

import (
	"fmt"
	"sync"
	"testing"
)

type customVerifyA struct {
	Val string `verify:"custom(onlyA)"`
}

func (customVerifyA) CustomVerify() VerifyFuncMap {
	return VerifyFuncMap{
		"onlyA": func(s string) error {
			if s != "A" {
				return fmt.Errorf("must be A")
			}
			return nil
		},
	}
}

type customVerifyB struct {
	Val string `verify:"custom(onlyB)"`
}

func (customVerifyB) CustomVerify() VerifyFuncMap {
	return VerifyFuncMap{
		"onlyB": func(s string) error {
			if s != "B" {
				return fmt.Errorf("must be B")
			}
			return nil
		},
	}
}

func TestVerifyConcurrentCustomVerifyNoDataRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if err := Verify(customVerifyA{Val: "A"}); err != nil {
					t.Errorf("customVerifyA valid failed: %v", err)
				}
				if err := Verify(customVerifyA{Val: "X"}); err == nil {
					t.Errorf("customVerifyA invalid unexpectedly passed")
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if err := Verify(customVerifyB{Val: "B"}); err != nil {
					t.Errorf("customVerifyB valid failed: %v", err)
				}
				if err := Verify(customVerifyB{Val: "Y"}); err == nil {
					t.Errorf("customVerifyB invalid unexpectedly passed")
				}
			}
		}()
	}
	wg.Wait()
}
