package balancers

import (
	"errors"
	"math/bits"
)

// Alloha's player protects its /bnsi playback API with a "Borth" header. The
// embed page carries a scrambled challenge in <meta name="viewporti">; the
// player unscrambles it with three deterministic character transpositions
// (gE, gg, gz in the minified bundle). The resulting string is the Base64URL
// payload (`nonce|timestamp|signature`) accepted by the API. These functions
// are a faithful port of that transform.

func allohaBorthFromMeta(meta string) (string, error) {
	if meta == "" {
		return "", errors.New("alloha: пустой challenge embed-страницы")
	}
	for i := 0; i < len(meta); i++ {
		if meta[i] >= 0x80 {
			return "", errors.New("alloha: challenge содержит не-ASCII символы")
		}
	}
	return allohaGZ(allohaGG(allohaGE(meta))), nil
}

// allohaGE groups characters by the bit length of their original index.
func allohaGE(s string) string {
	n := len(s)
	if n <= 1 {
		return s
	}
	gb := 0
	for (1 << gb) < n {
		gb++
	}
	indexBucket := func(i int) int {
		if i == 0 {
			return 0
		}
		return bits.Len(uint(i))
	}
	counts := make([]int, gb+1)
	for i := 0; i < n; i++ {
		counts[indexBucket(i)]++
	}
	buckets := make([]string, gb+1)
	pos := 0
	for b := gb; b >= 0; b-- {
		buckets[b] = s[pos : pos+counts[b]]
		pos += counts[b]
	}
	counters := make([]int, gb+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := indexBucket(i)
		out[i] = buckets[b][counters[b]]
		counters[b]++
	}
	return string(out)
}

// allohaGG groups characters by the number of trailing zero bits of their
// original index (index 0 lands in the last bucket).
func allohaGG(s string) string {
	n := len(s)
	if n <= 1 {
		return s
	}
	gb := 0
	for (1 << gb) < n {
		gb++
	}
	indexBucket := func(i int) int {
		if i == 0 {
			return gb
		}
		return bits.TrailingZeros(uint(i))
	}
	counts := make([]int, gb+1)
	for i := 0; i < n; i++ {
		counts[indexBucket(i)]++
	}
	buckets := make([]string, gb+1)
	pos := 0
	for b := 0; b <= gb; b++ {
		buckets[b] = s[pos : pos+counts[b]]
		pos += counts[b]
	}
	counters := make([]int, gb+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := indexBucket(i)
		out[i] = buckets[b][counters[b]]
		counters[b]++
	}
	return string(out)
}

// allohaGZ redistributes characters along the additive step-2 permutation
// modulo the smallest prime >= len+1.
func allohaGZ(s string) string {
	n := len(s)
	if n <= 1 {
		return s
	}
	prime := n + 1
	if prime < 2 {
		prime = 2
	}
	for !allohaIsPrime(prime) {
		prime++
	}
	used := make([]bool, n)
	order := make([]int, 0, n)
	j := 0
	for len(order) < n {
		j = (j + 2) % prime
		if j < n && !used[j] {
			order = append(order, j)
			used[j] = true
		}
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[order[i]] = s[i]
	}
	return string(out)
}

func allohaIsPrime(n int) bool {
	if n < 2 {
		return false
	}
	if n%2 == 0 {
		return n == 2
	}
	for d := 3; d*d <= n; d += 2 {
		if n%d == 0 {
			return false
		}
	}
	return true
}
