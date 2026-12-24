package gate

import (
	"context"
	"sync"
	"time"
)

// buckets — «ведро жетонов» на ключ: rate в секунду, запас burst.
type buckets struct {
	rate, burst float64
	mu          sync.Mutex
	m           map[string]bucket
}

type bucket struct {
	left float64
	at   time.Time
}

func newBuckets(rate, burst float64) *buckets {
	return &buckets{rate: rate, burst: burst, m: map[string]bucket{}}
}

func (b *buckets) allow(key string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.m) > 50_000 {
		full := time.Duration(b.burst / b.rate * float64(time.Second))
		for k, x := range b.m {
			if now.Sub(x.at) > full {
				delete(b.m, k)
			}
		}
	}
	x, ok := b.m[key]
	if !ok {
		x.left = b.burst
	} else {
		x.left = min(b.burst, x.left+now.Sub(x.at).Seconds()*b.rate)
	}
	x.at = now
	ok = x.left >= 1
	if ok {
		x.left--
	}
	b.m[key] = x
	return ok
}

// queues — очередь записей пилота. Прогресс хранится одним JSON: две одновременные записи
// (сайт и программа, быстрые ответы) затёрли бы друг друга или столкнулись при первой.
type queues struct {
	mu sync.Mutex
	m  map[int64]*queue
}

type queue struct {
	turn  chan struct{}
	users int
}

// enter ждёт очереди. Ложь — ждали слишком долго или клиент ушёл.
func (q *queues) enter(ctx context.Context, pilot int64, wait time.Duration) (leave func(), ok bool) {
	q.mu.Lock()
	x := q.m[pilot]
	if x == nil {
		x = &queue{turn: make(chan struct{}, 1)}
		q.m[pilot] = x
	}
	x.users++
	q.mu.Unlock()
	drop := func() {
		q.mu.Lock()
		if x.users--; x.users == 0 {
			delete(q.m, pilot)
		}
		q.mu.Unlock()
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case x.turn <- struct{}{}:
		return func() { <-x.turn; drop() }, true
	case <-ctx.Done():
	case <-t.C:
	}
	drop()
	return nil, false
}
