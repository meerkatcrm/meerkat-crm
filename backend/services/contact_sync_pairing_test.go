package services

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"meerkat/clock"
	"meerkat/models"

	"github.com/emersion/go-vcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func putRemoteCard(t *testing.T, env *contactSyncEnv, uid string, extra ...string) {
	t.Helper()
	lines := append([]string{"BEGIN:VCARD", "VERSION:3.0", "UID:" + uid}, extra...)
	lines = append(lines, "END:VCARD", "")
	env.remote.putRaw(t, uid, strings.Join(lines, "\r\n"))
}

// A name is not an identity: a sparse remote card must not replace the data of
// a local contact that merely has the same name.
func TestContactSyncNameAloneDoesNotPair(t *testing.T) {
	for _, direction := range []string{models.CardDAVDirectionTwoWay, models.CardDAVDirectionPull} {
		t.Run(direction, func(t *testing.T) {
			runContactSync(t, direction, func(t *testing.T, env *contactSyncEnv) {
				local := models.Contact{
					UserID: env.user.ID, Firstname: "John", Lastname: "Smith",
					Birthday: "1980-05-17", Note: "Met at the conference",
					Phones:    []models.ContactPhone{{Type: "cell", Value: "+49 170 1111111"}},
					Addresses: []models.ContactAddress{{Street: "Main St 1", City: "Berlin"}},
				}
				require.NoError(t, env.db.Create(&local).Error)
				putRemoteCard(t, env, "uid-other-john", "FN:John Smith", "N:Smith;John;;;", "TEL;TYPE=WORK:+49 30 2222222")

				stats := env.sync(t)

				assert.Equal(t, 1, stats.PulledCreated)
				assert.Equal(t, 0, stats.PulledUpdated)
				require.Len(t, env.localContacts(t), 2)

				var kept models.Contact
				require.NoError(t, env.db.First(&kept, local.ID).Error)
				assert.Equal(t, "1980-05-17", kept.Birthday)
				assert.Equal(t, "Met at the conference", kept.Note)
				require.Len(t, kept.Phones, 1)
				assert.Equal(t, "+491701111111", kept.Phones[0].Value)
				require.Len(t, kept.Addresses, 1)
			})
		})
	}
}

// A first pairing has no merge base, so what only the local contact has is kept
// and, with two-way sync, sent to the server.
func TestContactSyncFirstPairingKeepsLocalOnlyValues(t *testing.T) {
	for _, direction := range []string{models.CardDAVDirectionTwoWay, models.CardDAVDirectionPull} {
		t.Run(direction, func(t *testing.T) {
			runContactSync(t, direction, func(t *testing.T, env *contactSyncEnv) {
				local := models.Contact{
					UserID: env.user.ID, Firstname: "Frank", Lastname: "Match",
					MiddleName: "Otto", Suffix: "Jr.",
					Birthday: "1975-02-03", Note: "Likes sailing", Circles: []string{"Friends"},
					Emails:    []models.ContactEmail{{Type: "home", Value: "frank@example.com"}},
					Phones:    []models.ContactPhone{{Type: "cell", Value: "+49 170 1111111"}},
					Addresses: []models.ContactAddress{{Street: "Main St 1", City: "Berlin"}},
				}
				require.NoError(t, env.db.Create(&local).Error)
				putRemoteCard(t, env, "uid-remote-frank", "FN:Frank Match", "N:Match;Frank;;;",
					"EMAIL;TYPE=HOME:frank@example.com", "TEL;TYPE=WORK:+49 30 2222222", "CATEGORIES:Family")

				stats := env.sync(t)
				assert.Equal(t, 0, stats.Conflicts)

				contacts := env.localContacts(t)
				require.Len(t, contacts, 1)
				merged := contacts[0]
				assert.Equal(t, "uid-remote-frank", merged.VCardUID)
				assert.Equal(t, "1975-02-03", merged.Birthday)
				assert.Equal(t, "Likes sailing", merged.Note)
				assert.Equal(t, "Otto", merged.MiddleName)
				assert.Equal(t, "Jr.", merged.Suffix)
				require.Len(t, merged.Emails, 1)
				require.Len(t, merged.Phones, 2)
				// The winning side's value stays the primary one.
				assert.Equal(t, "+49302222222", merged.Phones[0].Value)
				assert.Equal(t, "+491701111111", merged.Phones[1].Value)
				require.Len(t, merged.Addresses, 1)
				assert.Equal(t, []string{"Family", "Friends"}, []string(merged.Circles))

				card, ok := env.remote.card(t, "uid-remote-frank")
				require.True(t, ok)
				if direction == models.CardDAVDirectionTwoWay {
					assert.Equal(t, 1, stats.PushedUpdated)
					assert.Len(t, card[vcard.FieldTelephone], 2)
					assert.Equal(t, "Likes sailing", card.Value(vcard.FieldNote))
					require.Len(t, card[vcard.FieldCategories], 2)
					assert.ElementsMatch(t, []string{"Family", "Friends"}, []string{
						card[vcard.FieldCategories][0].Value,
						card[vcard.FieldCategories][1].Value,
					})
				} else {
					assert.Len(t, card[vcard.FieldTelephone], 1)
				}

				// Both sides agree now: nothing left to do.
				assert.Equal(t, ContactSyncStats{}, env.sync(t))
			})
		})
	}
}

// A full listing that leaves out most synced contacts is what an emptied or
// replaced address book looks like. Nothing may go to the trash for it.
func TestContactSyncRefusesImpliedMassDeletion(t *testing.T) {
	runContactSync(t, models.CardDAVDirectionTwoWay, func(t *testing.T, env *contactSyncEnv) {
		const total = 6
		for i := 0; i < total; i++ {
			env.remote.putContact(t, fmt.Sprintf("uid-mass-%d", i), "Person", fmt.Sprintf("Nr%d", i), fmt.Sprintf("p%d@example.com", i))
		}
		env.sync(t)
		require.Len(t, env.localContacts(t), total)

		for i := 0; i < total; i++ {
			env.remote.deleteContact(t, fmt.Sprintf("uid-mass-%d", i))
		}
		// A lost sync token makes the server answer with a full listing.
		env.conn.SyncToken = ""

		_, err := env.service.SyncConnection(context.Background(), env.db, env.cfg, env.conn, clock.Real())

		require.ErrorIs(t, err, ErrContactSyncMassDeletion)
		assert.Len(t, env.localContacts(t), total)
		assert.Len(t, env.links(t), total)
		var conn models.CardDAVConnection
		require.NoError(t, env.db.First(&conn, env.conn.ID).Error)
		assert.Equal(t, models.CardDAVSyncStatusError, conn.LastSyncStatus)
	})
}

// A few contacts deleted on the server are still deleted here.
func TestContactSyncImpliedDeletionOfAFewStillApplies(t *testing.T) {
	runContactSync(t, models.CardDAVDirectionTwoWay, func(t *testing.T, env *contactSyncEnv) {
		for i := 0; i < 6; i++ {
			env.remote.putContact(t, fmt.Sprintf("uid-few-%d", i), "Person", fmt.Sprintf("Nr%d", i), fmt.Sprintf("p%d@example.com", i))
		}
		env.sync(t)
		env.remote.deleteContact(t, "uid-few-0")
		env.remote.deleteContact(t, "uid-few-1")
		env.conn.SyncToken = ""

		stats := env.sync(t)

		assert.Equal(t, 2, stats.PulledDeleted)
		assert.Len(t, env.localContacts(t), 4)
	})
}

// When the local side is the newer one, its card is pushed. What only the server's
// card has must be in that card too, the parts no column holds included.
func TestContactSyncFirstPairingLocalWinsKeepsRemoteOnlyValues(t *testing.T) {
	runContactSync(t, models.CardDAVDirectionTwoWay, func(t *testing.T, env *contactSyncEnv) {
		local := models.Contact{
			UserID: env.user.ID, Firstname: "Frank", Lastname: "Match", MiddleName: "Otto", Circles: []string{"Friends"},
			Emails: []models.ContactEmail{{Type: "home", Value: "frank@example.com"}},
			Phones: []models.ContactPhone{{Type: "cell", Value: "+49 170 1111111"}},
		}
		require.NoError(t, env.db.Create(&local).Error)
		putRemoteCard(t, env, "uid-remote-frank", "FN:Frank Match", "N:Match;Frank;;;",
			"EMAIL;TYPE=HOME:frank@example.com", "TEL;TYPE=WORK,FAX:+49 30 2222222",
			"X-CUSTOM-FIELD:kept", "CATEGORIES:Family", "GENDER:M", "PRONOUNS:he/him")
		env.remote.setRemoteRevision(t, "uid-remote-frank", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))

		stats := env.sync(t)
		assert.Equal(t, 1, stats.PushedUpdated)

		contacts := env.localContacts(t)
		require.Len(t, contacts, 1)
		require.Len(t, contacts[0].Phones, 2)
		assert.Equal(t, "+491701111111", contacts[0].Phones[0].Value, "the newer side's value stays first")
		assert.Equal(t, []string{"Friends", "Family"}, []string(contacts[0].Circles))
		assert.Equal(t, "male", contacts[0].Gender)
		assert.Equal(t, "he/him", contacts[0].Pronouns)

		card, ok := env.remote.card(t, "uid-remote-frank")
		require.True(t, ok)
		assert.Equal(t, "kept", card.Value("X-CUSTOM-FIELD"))
		assert.Equal(t, "Otto", card.Name().AdditionalName)
		assert.Equal(t, "he/him", card.Value("PRONOUNS"))
		require.Len(t, card[vcard.FieldTelephone], 2)
		var faxTypes []string
		for _, tel := range card[vcard.FieldTelephone] {
			if tel.Value == "+49302222222" {
				faxTypes = tel.Params[vcard.ParamType]
			}
		}
		assert.ElementsMatch(t, []string{"WORK", "FAX"}, faxTypes)

		assert.Equal(t, ContactSyncStats{}, env.sync(t))
	})
}

// The card states the country of a number the local contact still has as typed.
func TestContactSyncFirstPairingKeepsAConvertedNumber(t *testing.T) {
	runContactSync(t, models.CardDAVDirectionTwoWay, func(t *testing.T, env *contactSyncEnv) {
		setCountry(t, env.db, env.user.ID, "FR")
		local := models.Contact{
			UserID: env.user.ID, Firstname: "Frank", Lastname: "Match",
			Emails: []models.ContactEmail{{Type: "home", Value: "frank@example.com"}},
			Phones: []models.ContactPhone{{Type: "cell", Value: "06 12 34 56 78"}},
		}
		require.NoError(t, env.db.Create(&local).Error)
		putRemoteCard(t, env, "uid-remote-frank", "FN:Frank Match", "N:Match;Frank;;;",
			"EMAIL;TYPE=HOME:frank@example.com", "TEL;TYPE=WORK:+33 6 12 34 56 78")
		env.remote.setRemoteRevision(t, "uid-remote-frank", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))

		env.sync(t)

		assert.Equal(t, []models.ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}}, storedPhones(t, env.db, local.ID))
		card, ok := env.remote.card(t, "uid-remote-frank")
		require.True(t, ok)
		require.Len(t, card[vcard.FieldTelephone], 1)
		assert.Equal(t, "+33612345678", card.Value(vcard.FieldTelephone))
		assert.Equal(t, ContactSyncStats{}, env.sync(t))
	})
}

func TestKeepMissingValuesClampsTheJoinedNote(t *testing.T) {
	dst := models.Contact{Note: strings.Repeat("a", models.MaxNoteLength-10)}
	src := models.Contact{Note: strings.Repeat("b", 100)}

	require.True(t, keepMissingValues(&dst, &src, ""))

	assert.Len(t, []rune(dst.Note), models.MaxNoteLength)
	assert.True(t, strings.HasSuffix(dst.Note, "b"))
}

func TestKeepMissingValuesJoinsNotesOnlyWhereTheyDiffer(t *testing.T) {
	for name, tc := range map[string]struct{ dst, src, want string }{
		"other side has none":    {"Met at the conference", "", "Met at the conference"},
		"only other side has":    {"", "Likes sailing", "Likes sailing"},
		"other holds this whole": {"Met at the conference", "Met at the conference. She likes sailing", "Met at the conference. She likes sailing"},
		"this holds other whole": {"Met at the conference. She likes sailing", "likes sailing", "Met at the conference. She likes sailing"},
		"different":              {"Met at the conference", "Likes sailing", "Met at the conference\n\nLikes sailing"},
	} {
		t.Run(name, func(t *testing.T) {
			dst := models.Contact{Note: tc.dst}
			keepMissingValues(&dst, &models.Contact{Note: tc.src}, "")
			assert.Equal(t, tc.want, dst.Note)
		})
	}
}
