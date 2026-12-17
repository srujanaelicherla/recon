package workspaces

import (
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/srujanaelicherla/recon/internal/platform/apperr"
)

const (
	RoleOwner         = "owner"
	RoleAdministrator = "administrator"
	RoleAccountant    = "accountant"
	RoleViewer        = "viewer"
)

func CanUpdateSettings(role string) bool {
	return role == RoleOwner || role == RoleAdministrator
}

func CanManageMembers(role string) bool {
	return role == RoleOwner
}

func CanEnqueueJob(role string) bool {
	return role == RoleOwner || role == RoleAdministrator || role == RoleAccountant
}

func CanRecordBooks(role string) bool {
	return role == RoleOwner || role == RoleAdministrator || role == RoleAccountant
}

func CanRead(role string) bool {
	switch role {
	case RoleOwner, RoleAdministrator, RoleAccountant, RoleViewer:
		return true
	default:
		return false
	}
}

var (
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	prefixPattern   = regexp.MustCompile(`^[A-Z0-9-]{1,12}$`)
	gstinPattern    = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	assignableRoles = map[string]struct{}{
		RoleAdministrator: {},
		RoleAccountant:    {},
		RoleViewer:        {},
	}
)

func ValidateCreate(name, businessType, timezone, currency string, fyStart int) (string, string, string, string, int, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", "", "", "", 0, apperr.New(http.StatusUnprocessableEntity, "invalid_name", "Enter a business name of 1 to 120 characters.")
	}
	switch businessType {
	case "freelancer", "agency", "startup", "other":
	default:
		return "", "", "", "", 0, apperr.New(http.StatusUnprocessableEntity, "invalid_business_type", "Choose a business type.")
	}
	if strings.TrimSpace(timezone) == "" {
		timezone = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return "", "", "", "", 0, apperr.New(http.StatusUnprocessableEntity, "invalid_timezone", "Choose a valid IANA time zone.")
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		currency = "INR"
	}
	if !currencyPattern.MatchString(currency) {
		return "", "", "", "", 0, apperr.New(http.StatusUnprocessableEntity, "invalid_currency", "Use a three-letter ISO currency code.")
	}
	if fyStart == 0 {
		fyStart = 4
	}
	if fyStart < 1 || fyStart > 12 {
		return "", "", "", "", 0, apperr.New(http.StatusUnprocessableEntity, "invalid_financial_year", "Financial year start month must be from 1 to 12.")
	}
	return name, businessType, timezone, currency, fyStart, nil
}

type Settings struct {
	Name                string
	BusinessType        string
	Timezone            string
	BaseCurrency        string
	FYStartMonth        int
	GSTIN               *string
	InvoicePrefix       string
	PaymentInstructions string
	AutoConfirmStrict   bool
	FileRetentionDays   int
}

func ValidateSettings(in Settings) (Settings, error) {
	name, businessType, timezone, currency, fy, err := ValidateCreate(in.Name, in.BusinessType, in.Timezone, in.BaseCurrency, in.FYStartMonth)
	if err != nil {
		return Settings{}, err
	}
	prefix := strings.ToUpper(strings.TrimSpace(in.InvoicePrefix))
	if prefix == "" {
		prefix = "INV"
	}
	if !prefixPattern.MatchString(prefix) {
		return Settings{}, apperr.New(http.StatusUnprocessableEntity, "invalid_prefix", "Invoice prefix must be 1 to 12 letters, digits, or hyphens.")
	}
	if utf8.RuneCountInString(in.PaymentInstructions) > 2000 {
		return Settings{}, apperr.New(http.StatusUnprocessableEntity, "invalid_instructions", "Payment instructions must be 2000 characters or fewer.")
	}
	if in.FileRetentionDays < 1 || in.FileRetentionDays > 365 {
		return Settings{}, apperr.New(http.StatusUnprocessableEntity, "invalid_retention", "File retention must be between 1 and 365 days.")
	}
	var gstin *string
	if in.GSTIN != nil {
		value := strings.ToUpper(strings.TrimSpace(*in.GSTIN))
		if value != "" {
			if !gstinPattern.MatchString(value) {
				return Settings{}, apperr.New(http.StatusUnprocessableEntity, "invalid_gstin", "GSTIN must be a 15-character GSTIN, or left blank.")
			}
			gstin = &value
		}
	}
	return Settings{
		Name:                name,
		BusinessType:        businessType,
		Timezone:            timezone,
		BaseCurrency:        currency,
		FYStartMonth:        fy,
		GSTIN:               gstin,
		InvoicePrefix:       prefix,
		PaymentInstructions: strings.TrimSpace(in.PaymentInstructions),
		AutoConfirmStrict:   in.AutoConfirmStrict,
		FileRetentionDays:   in.FileRetentionDays,
	}, nil
}

func ValidateAssignableRole(role string) error {
	if _, ok := assignableRoles[role]; !ok {
		return apperr.New(http.StatusUnprocessableEntity, "invalid_role", "Choose administrator, accountant, or viewer.")
	}
	return nil
}
