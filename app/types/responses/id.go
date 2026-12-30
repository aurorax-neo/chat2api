package responses

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"
)

var idSeq atomic.Uint64

func nextUniqueID(prefix string) string {
	seq := idSeq.Add(1)
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("%s_%x_%x_%s", prefix, time.Now().UnixNano(), seq, hex.EncodeToString(rnd[:]))
}

func ResponseID() string {
	return nextUniqueID("resp")
}

func MessageID() string {
	return nextUniqueID("msg")
}

func EventID() string {
	return nextUniqueID("evt")
}
