// Package fuzzy finds people by a name that may be misspelled or misheard: an assistant
// that takes dictation writes "Maier" for Meyer and "Catherine" for Katrin.
package fuzzy

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	// soundsAlike is the score of two words that are spelled differently and sound the same.
	soundsAlike = 0.9
	// minSimilarity is the Jaro-Winkler similarity below which two words are unrelated.
	minSimilarity = 0.8
	// joinedWords is the score of words that match once they are written together.
	joinedWords = 0.85
)

// Score says how well query names the person with these names (first name, last name,
// nickname and so on), from 0 to 1. Each word of the query is compared to its best
// match among the words of the names, so the order and the names left out do not matter.
func Score(query string, names ...string) float64 {
	q, n := words(query), words(strings.Join(names, " "))
	if len(q) == 0 || len(n) == 0 {
		return 0
	}
	var sum float64
	for _, qw := range q {
		var best float64
		for i, nw := range n {
			best = max(best, similarity(qw, nw))
			// Dictation joins words: "Annalena" for Anna Lena. So does a name written
			// family name first without a space: 李伟 for 伟 (given) 李 (family).
			if i > 0 && (soundsLike(qw, n[i-1]+nw) || soundsLike(qw, nw+n[i-1])) {
				best = max(best, joinedWords)
			}
		}
		sum += best
	}
	score := sum / float64(len(q))
	// And it splits them: "Anna Lena" for Annalena.
	if joined := strings.Join(q, ""); len(q) > 1 && slices.ContainsFunc(n, func(nw string) bool { return soundsLike(joined, nw) }) {
		score = max(score, joinedWords)
	}
	return score
}

// similarity compares two folded words.
func similarity(a, b string) float64 {
	if a == b {
		return 1
	}
	score := jaroWinkler(a, b)
	if score < minSimilarity {
		score = 0
	}
	if soundsLike(a, b) {
		score = max(score, soundsAlike)
	}
	return score
}

func soundsLike(a, b string) bool {
	key := cologne(a)
	return a == b || key != "" && key == cologne(b)
}

// words splits s into its words, lower-cased and without accents ("Zoë" is "zoe", "Weiß" is "weiss").
func words(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ReplaceAll(s, "ß", "ss")) {
		switch {
		case unicode.Is(unicode.Mn, r): // an accent
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

// jaroWinkler is the Jaro-Winkler similarity of a and b, from 0 to 1. It forgives
// swapped and wrong letters, and counts a shared beginning for more.
func jaroWinkler(s, t string) float64 {
	a, b := []rune(s), []rune(t)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	window := max(max(len(a), len(b))/2-1, 0)
	matchedA, matchedB := make([]bool, len(a)), make([]bool, len(b))
	matches := 0
	for i := range a {
		for j := max(0, i-window); j < min(len(b), i+window+1); j++ {
			if !matchedB[j] && a[i] == b[j] {
				matchedA[i], matchedB[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions, j := 0, 0
	for i := range a {
		if !matchedA[i] {
			continue
		}
		for !matchedB[j] {
			j++
		}
		if a[i] != b[j] {
			transpositions++
		}
		j++
	}
	m := float64(matches)
	jaro := (m/float64(len(a)) + m/float64(len(b)) + (m-float64(transpositions)/2)/m) / 3
	prefix := 0
	for prefix < min(4, len(a), len(b)) && a[prefix] == b[prefix] {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}

// cologne is the Kölner Phonetik key of a folded word: words that sound alike share one
// ("meyer", "maier" and "mayr" are all 67). It is made for German and does well on
// other European names; a word without Latin letters has no key.
func cologne(word string) string {
	var letters []rune
	for _, r := range word {
		if r >= 'a' && r <= 'z' {
			letters = append(letters, r)
		}
	}
	at := func(i int) rune {
		if i < 0 || i >= len(letters) {
			return 0
		}
		return letters[i]
	}
	var key []byte
	var last byte
	for i, r := range letters {
		prev, next := at(i-1), at(i+1)
		var code string
		switch r {
		case 'a', 'e', 'i', 'j', 'o', 'u', 'y':
			code = "0"
		case 'h':
			continue
		case 'b':
			code = "1"
		case 'p':
			code = "1"
			if next == 'h' {
				code = "3"
			}
		case 'd', 't':
			code = "2"
			if strings.ContainsRune("csz", next) && next != 0 {
				code = "8"
			}
		case 'f', 'v', 'w':
			code = "3"
		case 'g', 'k', 'q':
			code = "4"
		case 'c':
			code = "8"
			switch {
			case next == 0:
			case i == 0:
				if strings.ContainsRune("ahkloqrux", next) {
					code = "4"
				}
			case prev != 's' && prev != 'z' && strings.ContainsRune("ahkoqux", next):
				code = "4"
			}
		case 'x':
			code = "48"
			if prev == 'c' || prev == 'k' || prev == 'q' {
				code = "8"
			}
		case 'l':
			code = "5"
		case 'm', 'n':
			code = "6"
		case 'r':
			code = "7"
		case 's', 'z':
			code = "8"
		}
		for _, digit := range []byte(code) {
			// A sound said twice counts once, and vowels count only at the start.
			if digit != last && (digit != '0' || len(key) == 0) {
				key = append(key, digit)
			}
			last = digit
		}
	}
	return string(key)
}
