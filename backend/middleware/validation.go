package middleware

import (
	"fmt"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// Global validator instance
// validate reports Go field names (the Gin endpoints' error keys); validateJSON
// reports JSON names, for huma operations, whose own errors use JSON names too.
var validate, validateJSON = newValidator(false), newValidator(true)

func newValidator(jsonNames bool) *validator.Validate {
	v := validator.New()
	if jsonNames {
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				return ""
			}
			return name
		})
	}
	for _, custom := range []struct {
		tag string
		fn  validator.Func
	}{
		{"phone", validatePhone},
		{"birthday", validateBirthday},
		{"partialdate", validatePartialDate},
		{"deceased_date", validateDeceasedDate},
		{"strong_password", validateStrongPassword},
		{"unique_circles", validateUniqueCircles},
		{"no_at_sign", validateNoAtSign},
		{"safeurl", validateSafeURL},
	} {
		if err := v.RegisterValidation(custom.tag, custom.fn); err != nil {
			panic(fmt.Sprintf("register validator %q: %v", custom.tag, err))
		}
	}
	return v
}

// ValidationError represents a validation error response
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidateStruct validates a struct and returns formatted errors
func ValidateStruct(obj interface{}) []ValidationError {
	return validateWith(validate, obj)
}

// ValidateStructJSON is ValidateStruct with JSON field names, for huma operations.
func ValidateStructJSON(obj interface{}) []ValidationError {
	return validateWith(validateJSON, obj)
}

func validateWith(v *validator.Validate, obj interface{}) []ValidationError {
	var errors []ValidationError
	err := v.Struct(obj)
	if err != nil {
		for _, err := range err.(validator.ValidationErrors) {
			errors = append(errors, ValidationError{
				Field:   err.Field(),
				Message: formatValidationError(err),
			})
		}
	}
	return errors
}

// formatValidationError creates user-friendly error messages
func formatValidationError(err validator.FieldError) string {
	field := err.Field()

	switch err.Tag() {
	case "required":
		return field + " is required"
	case "email":
		return field + " must be a valid email address"
	case "min":
		return field + " must be at least " + err.Param() + " characters"
	case "max":
		return field + " must be at most " + err.Param() + " characters"
	case "phone":
		return field + " must be a valid phone number"
	case "birthday":
		return field + " must be in YYYY-MM-DD format (use --MM-DD if year unknown)"
	case "deceased_date":
		return field + " must be a valid past date (YYYY-MM-DD) on or after the birthday"
	case "strong_password":
		return field + " is too weak. Use a longer password (15+ characters) or a passphrase (20+ characters). Avoid common passwords."
	case "unique_circles":
		return field + " cannot contain duplicate circles"
	case "no_at_sign":
		return field + " cannot contain the @ character"
	case "url":
		return field + " must be a valid URL"
	case "safeurl":
		return field + " uses an unsafe URL scheme"
	default:
		return field + " is invalid"
	}
}

// SanitizeString removes potentially dangerous characters and trims whitespace
func SanitizeString(s string) string {
	// Trim whitespace
	s = strings.TrimSpace(s)

	// Remove null bytes
	s = strings.ReplaceAll(s, "\x00", "")

	// Remove control characters except newlines and tabs
	s = removeControlChars(s)

	return s
}

// removeControlChars removes control characters except newlines and tabs
func removeControlChars(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return -1
		}
		return r
	}, s)
}

// validatePhone validates phone number format
// Accepts: +1234567890, (123) 456-7890, 123-456-7890, etc.
func validatePhone(fl validator.FieldLevel) bool {
	phone := fl.Field().String()
	// Allow empty (use 'required' tag if needed)
	return phone == "" || IsValidPhone(phone)
}

// IsValidPhone reports whether phone has between 3 and 20 digits. It is the one
// rule for contact editing and for import, so that a number accepted by one is
// accepted by the other. Only digits count, not the plus sign or formatting
// characters, and a digit of any script counts ("١٢٣" as much as "123").
// Three- and four-digit service numbers are valid contacts too.
func IsValidPhone(phone string) bool {
	digits := 0
	for _, r := range phone {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits >= 3 && digits <= 20
}

// rejects values whose URL scheme can execute scripts when the value is rendered as link
func validateSafeURL(fl validator.FieldLevel) bool {
	raw := strings.TrimSpace(fl.Field().String())
	if raw == "" {
		return true
	}
	normalized := strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return unicode.ToLower(r)
	}, raw)
	// Only a leading "scheme:" is dangerous; a bare "host:port" or path is fine.
	if i := strings.IndexByte(normalized, ':'); i > 0 {
		switch normalized[:i] {
		case "javascript", "data", "vbscript", "file":
			return false
		}
	}
	return true
}

var birthdayRe = regexp.MustCompile(`^(--|\d{4}-)\d{2}-\d{2}$`)

// validateBirthday validates the shape YYYY-MM-DD, or --MM-DD when the year is
// unknown. It does not check that the date exists: imports and CardDAV store
// dates checked for shape only, every edit sends the stored birthday back, and a
// stricter check here would block all edits of such a contact.
func validateBirthday(fl validator.FieldLevel) bool {
	birthday := fl.Field().String()
	return birthday == "" || birthdayRe.MatchString(birthday)
}

// validateDeceasedDate validates that a deceased date is a full YYYY-MM-DD
// date, not after today in any timezone, and not before the contact's Birthday
// (when Birthday is present and has a known year).
func validateDeceasedDate(fl validator.FieldLevel) bool {
	deceasedDate := fl.Field().String()
	if deceasedDate == "" {
		return true
	}

	match, _ := regexp.MatchString(`^\d{4}-\d{2}-\d{2}$`, deceasedDate)
	if !match {
		return false
	}

	parsedDeceased, err := time.Parse("2006-01-02", deceasedDate)
	if err != nil {
		return false
	}
	// A calendar date can already be today east of UTC while UTC is still on
	// the previous day. UTC+14 is the furthest ahead, so refuse only a date
	// after the current day there.
	nowAhead := time.Now().UTC().Add(14 * time.Hour)
	todayAhead := time.Date(nowAhead.Year(), nowAhead.Month(), nowAhead.Day(), 0, 0, 0, 0, time.UTC)
	if parsedDeceased.After(todayAhead) {
		return false
	}

	birthdayField := fl.Parent().FieldByName("Birthday")
	if birthdayField.IsValid() && birthdayField.Kind() == reflect.String {
		birthday := birthdayField.String()
		if birthday != "" && !strings.HasPrefix(birthday, "--") {
			if parsedBirthday, err := time.Parse("2006-01-02", birthday); err == nil {
				if parsedDeceased.Before(parsedBirthday) {
					return false
				}
			}
		}
	}

	return true
}

// validatePartialDate validates date format YYYY, YYYY-MM, or YYYY-MM-DD
var partialDateRe = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

func validatePartialDate(fl validator.FieldLevel) bool {
	v := fl.Field().String()
	if v == "" {
		return true // Allow empty (use 'required' tag if needed)
	}

	if !partialDateRe.MatchString(v) {
		return false
	}

	for _, layout := range []string{"2006-01-02", "2006-01", "2006"} {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	return false
}

// validateStrongPassword checks password strength based on entropy
func validateStrongPassword(fl validator.FieldLevel) bool {
	password := fl.Field().String()

	// Check if it's a common password
	if IsCommonPassword(password) {
		return false
	}

	// Check entropy
	err := ValidatePasswordStrength(password)
	return err == nil
}

// validateUniqueCircles checks that all circles in the slice are unique (case-insensitive)
func validateUniqueCircles(fl validator.FieldLevel) bool {
	circles := fl.Field()
	if circles.Kind() != reflect.Slice {
		return true // Not a slice, let other validators handle this
	}

	seen := make(map[string]bool)
	for i := 0; i < circles.Len(); i++ {
		circle := circles.Index(i)
		if circle.Kind() != reflect.String {
			continue // Skip non-string elements
		}

		circleValue := strings.ToLower(strings.TrimSpace(circle.String()))
		if circleValue == "" {
			continue // Skip empty strings
		}

		if seen[circleValue] {
			return false // Duplicate found
		}
		seen[circleValue] = true
	}

	return true
}

// validateNoAtSign checks that a string field does not contain the @ character
func validateNoAtSign(fl validator.FieldLevel) bool {
	value := fl.Field().String()
	return !strings.Contains(value, "@")
}

// ValidateEmail validates email format with regex
func ValidateEmail(email string) bool {
	emailRegex := regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
	return emailRegex.MatchString(email)
}

// GetValidated retrieves and type-asserts the validated struct from context.
// This provides type-safe access to data set by ValidateJSONMiddleware.
func GetValidated[T any](c *gin.Context) (*T, *apperrors.AppError) {
	validated, exists := c.Get("validated")
	if !exists {
		return nil, apperrors.ErrInvalidInput("request", "validation data not found")
	}
	result, ok := validated.(*T)
	if !ok {
		return nil, apperrors.ErrInvalidInput("request", "invalid validation data type")
	}
	return result, nil
}

// ValidateJSONMiddleware validates JSON request body against a struct
// Usage: router.POST("/endpoint", ValidateJSONMiddleware(&MyStruct{}), handler)
func ValidateJSONMiddleware(template interface{}) gin.HandlerFunc {
	// Get the type of the template to create new instances per request
	templateType := reflect.TypeOf(template)
	if templateType.Kind() == reflect.Ptr {
		templateType = templateType.Elem()
	}

	return func(c *gin.Context) {
		// Create a new instance of the struct for each request
		obj := reflect.New(templateType).Interface()

		if err := c.ShouldBindJSON(obj); err != nil {
			logger.FromContext(c).Warn().Err(err).Msg("Invalid JSON in request body")

			appErr := apperrors.ErrInvalidInput("request body", err.Error())
			apperrors.AbortWithError(c, appErr)
			return
		}

		// Validate the struct
		if validationErrors := ValidateStruct(obj); len(validationErrors) > 0 {
			logger.FromContext(c).Warn().Interface("validation_errors", validationErrors).Msg("Validation failed")

			// Build detailed validation error
			appErr := apperrors.ErrValidation("Request validation failed")
			for _, ve := range validationErrors {
				appErr.WithDetails(ve.Field, ve.Message)
			}
			apperrors.AbortWithError(c, appErr)
			return
		}

		// Store validated object in context
		c.Set("validated", obj)
		c.Next()
	}
}
