package textproc

import (
	"math"
	"strings"
)

// AlignedPair — пара предложений оригинала и перевода.
type AlignedPair struct {
	Original, Translation, Status string
	ParaIdx                       int
}

func txNormLen(s string) float64 {
	n := 0
	for _, r := range s {
		if !txSpace(r) {
			n++
		}
	}
	return float64(max(1, n))
}

var txMoves = [5][2]int{{1, 1}, {1, 0}, {0, 1}, {2, 1}, {1, 2}}

// GaleChurchAlign выравнивает предложения по длине.
func GaleChurchAlign(src, tgt []string, para int) []AlignedPair {
	n, m := len(src), len(tgt)
	if n == 0 || m == 0 {
		out := make([]AlignedPair, 0, n+m)
		for _, s := range src {
			out = append(out, AlignedPair{s, "", "unaligned", para})
		}
		for _, t := range tgt {
			out = append(out, AlignedPair{"", t, "unaligned", para})
		}
		return out
	}
	// Очень длинные абзацы режем на пропорциональные куски, чтобы не раздувать матрицу.
	if int64(n)*int64(m) > 4_000_000 {
		k := 2
		for int64(n/k+1)*int64(m/k+1) > 4_000_000 {
			k++
		}
		k = min(k, n, m)
		if k > 1 {
			var out []AlignedPair
			for c := range k {
				out = append(out, GaleChurchAlign(src[c*n/k:(c+1)*n/k], tgt[c*m/k:(c+1)*m/k], para)...)
			}
			return out
		}
	}
	ls, lt := make([]float64, n), make([]float64, m)
	for i, s := range src {
		ls[i] = txNormLen(s)
	}
	for j, t := range tgt {
		lt[j] = txNormLen(t)
	}
	const inf = 1e18
	w := m + 1
	dp := make([]float64, (n+1)*w)
	for i := range dp {
		dp[i] = inf
	}
	bt := make([]uint8, (n+1)*w)
	dp[0] = 0
	for i := 0; i <= n; i++ {
		for j := 0; j <= m; j++ {
			cur := dp[i*w+j]
			if cur >= inf {
				continue
			}
			for mv, d := range txMoves {
				di, dj := d[0], d[1]
				ni, nj := i+di, j+dj
				if ni > n || nj > m {
					continue
				}
				c := 25.0
				if di > 0 && dj > 0 {
					a, b := ls[i], lt[j]
					if di == 2 {
						a += ls[i+1]
					}
					if dj == 2 {
						b += lt[j+1]
					}
					c = math.Abs(math.Log(max(a/b, 1e-6))) * 10.0
					if di != dj {
						c += 2.0
					}
				}
				at := ni*w + nj
				if cur+c < dp[at] {
					dp[at] = cur + c
					bt[at] = uint8(mv + 1)
				}
			}
		}
	}
	var rev []AlignedPair
	for i, j := n, m; i > 0 || j > 0; {
		d := txMoves[bt[i*w+j]-1]
		di, dj := d[0], d[1]
		s, t := strings.Join(src[i-di:i], " "), strings.Join(tgt[j-dj:j], " ")
		status := "unaligned"
		if di > 0 && dj > 0 {
			a, b := txNormLen(s), txNormLen(t)
			if max(a, b)/max(min(a, b), 1) <= 4.0 {
				status = "aligned"
			}
		}
		rev = append(rev, AlignedPair{s, t, status, para})
		i -= di
		j -= dj
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

// AlignSegments выравнивает два текста абзац за абзацем.
func AlignSegments(src, tgt Segmented) []AlignedPair {
	group := func(s Segmented) [][]string {
		out := make([][]string, len(s.Paragraphs))
		for _, x := range s.Sentences {
			out[x.ParaIdx] = append(out[x.ParaIdx], x.Body)
		}
		return out
	}
	a, b := group(src), group(tgt)
	var out []AlignedPair
	for i := range max(len(a), len(b)) {
		var s, t []string
		if i < len(a) {
			s = a[i]
		}
		if i < len(b) {
			t = b[i]
		}
		out = append(out, GaleChurchAlign(s, t, i)...)
	}
	return out
}
