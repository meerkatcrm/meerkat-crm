package fuzzy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCologne(t *testing.T) {
	// Reference keys of the Kölner Phonetik.
	for word, key := range map[string]string{
		"mullerludenscheidt": "65752682", "wikipedia": "3412", "breschnew": "17863",
		"meyer": "67", "maier": "67", "mayr": "67",
		"schmidt": "862", "smith": "862", "katrin": "4276", "catherine": "4276",
	} {
		assert.Equal(t, key, cologne(word), word)
	}
	assert.Empty(t, cologne("李"))
}

func TestScore(t *testing.T) {
	score := func(query string, names ...string) float64 { return Score(query, names...) }

	assert.Equal(t, 1.0, score("anna meyer", "Anna", "Meyer"))
	assert.Equal(t, 1.0, score("Meyer", "Anna", "Meyer"), "one of the names is enough")
	assert.Equal(t, 1.0, score("zoe weiss", "Zoë", "Weiß"), "accents and case do not count")
	assert.Equal(t, 1.0, score("李", "李", "伟"))

	// Misheard: spelled differently, sounding the same.
	assert.GreaterOrEqual(t, score("Anna Maier", "Anna", "Meyer"), 0.9)
	assert.GreaterOrEqual(t, score("Catherine Schmitt", "Katrin", "Schmidt"), 0.9)
	// Mistyped.
	assert.GreaterOrEqual(t, score("Jonh", "John", "Doe"), 0.9)
	// Words joined or split by dictation.
	assert.GreaterOrEqual(t, score("Annalena", "Anna Lena", "Koch"), 0.8)
	assert.GreaterOrEqual(t, score("Anna Lena", "Annalena", "Koch"), 0.8)
	assert.GreaterOrEqual(t, score("李伟", "伟", "", "李"), 0.8, "family name first, without a space")
	// A nickname counts like any other name.
	assert.Equal(t, 1.0, score("Bobby", "Robert", "Miller", "Bobby"))

	// The right person scores above a namesake, who is still a weak candidate.
	assert.Greater(t, score("Anna Maier", "Anna", "Meyer"), score("Anna Maier", "Anna", "Müller"))
	assert.InDelta(t, 0.5, score("Anna Maier", "Anna", "Müller"), 0.01)

	assert.Zero(t, score("Anna", "Peter", "Schulz"))
	assert.Zero(t, score("", "Anna"))
	assert.Zero(t, score("Anna"))
}
