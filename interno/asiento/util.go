package asiento

import (
	"context"
	"encoding/hex"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/ethereum/go-ethereum/common"
)

func texto(a common.Address) string { return "0x" + hex.EncodeToString(a[:]) }

// enParalelo hace n trabajos con h hilos (0 = los del ordenador) y para en el primer error.
func enParalelo(ctx context.Context, h, n int, f func(i int) error) error {
	if h <= 0 {
		h = runtime.GOMAXPROCS(0)
	}
	h = min(h, n)
	var sig atomic.Int64
	var g sync.WaitGroup
	var una sync.Once
	var mal error
	parar := make(chan struct{})
	for range h {
		g.Add(1)
		go func() {
			defer g.Done()
			defer func() {
				if x := recover(); x != nil {
					una.Do(func() { mal = fmt.Errorf("fallo interno: %v", x); close(parar) })
				}
			}()
			for {
				i := int(sig.Add(1)) - 1
				if i >= n {
					return
				}
				select {
				case <-parar:
					return
				case <-ctx.Done():
					una.Do(func() { mal = ctx.Err(); close(parar) })
					return
				default:
				}
				if err := f(i); err != nil {
					una.Do(func() { mal = err; close(parar) })
					return
				}
			}
		}()
	}
	g.Wait()
	return mal
}
