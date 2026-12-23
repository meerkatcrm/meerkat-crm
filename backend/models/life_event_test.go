package models

import (
	"reflect"
	"strconv"
	"testing"
)

// The struct tags cannot name the constant, so this holds them to it.
func TestLifeEventNoteLimit(t *testing.T) {
	field, _ := reflect.TypeOf(LifeEventInput{}).FieldByName("Note")
	limit := strconv.Itoa(MaxLifeEventNoteLength)
	if got := field.Tag.Get("validate"); got != "max="+limit {
		t.Errorf("validate tag is %q, want max=%s", got, limit)
	}
	if got := field.Tag.Get("maxLength"); got != limit {
		t.Errorf("maxLength tag is %q, want %s", got, limit)
	}
}
