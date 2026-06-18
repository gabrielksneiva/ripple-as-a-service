package amount

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Peersyst/xrpl-go/xrpl/currency"
)

var decimalXRP = regexp.MustCompile(`^(0|[1-9][0-9]*)([\.,][0-9]{1,6})?$`)

var ErrInvalidXRPAmount = errors.New("invalid XRP amount")

func ParseXRPToDrops(value string) (string, error) {
	if !decimalXRP.MatchString(value) {
		return "", fmt.Errorf("%w: use a positive decimal with up to 6 places", ErrInvalidXRPAmount)
	}
	value = strings.ReplaceAll(value, ",", ".")
	drops, err := currency.XrpToDrops(value)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidXRPAmount, err)
	}
	parsed, err := strconv.ParseUint(drops, 10, 64)
	if err != nil {
		return "", fmt.Errorf("%w: drops overflow", ErrInvalidXRPAmount)
	}
	if parsed == 0 {
		return "", fmt.Errorf("%w: amount must be greater than zero", ErrInvalidXRPAmount)
	}
	return drops, nil
}

func DropsToXRP(drops string) (string, error) {
	xrp, err := currency.DropsToXrp(drops)
	if err != nil {
		return "", fmt.Errorf("convert drops to XRP: %w", err)
	}
	return xrp, nil
}
