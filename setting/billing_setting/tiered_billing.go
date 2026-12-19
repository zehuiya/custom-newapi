package billing_setting

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/config"
)

const (
	BillingModeRatio      = "ratio"
	BillingModeTieredExpr = "tiered_expr"
)

// The config loader decodes directly into each field. Keep a stable holder
// even for JSON null, and only publish fully decoded, immutable maps.
// ConfigToMap copies fields by value, so the atomic itself must not be copied.
type billingTable struct {
	current *atomic.Pointer[map[string]string]
}

func newBillingTable() billingTable {
	table := billingTable{current: new(atomic.Pointer[map[string]string])}
	table.current.Store(&map[string]string{})
	return table
}

func (t billingTable) snapshot() map[string]string {
	if t.current == nil {
		return nil
	}
	return *t.current.Load()
}

func (t billingTable) MarshalJSON() ([]byte, error) {
	return common.Marshal(t.snapshot())
}

func (t *billingTable) UnmarshalJSON(data []byte) error {
	var next map[string]string
	if err := common.Unmarshal(data, &next); err != nil {
		return err
	}
	// Standalone zero-value settings may be decoded before registration.
	// The shared tables are initialized before any readers start.
	if t.current == nil {
		t.current = new(atomic.Pointer[map[string]string])
	}
	t.current.Store(&next)
	return nil
}

// BillingSetting is managed by config.GlobalConfig.Register.
// DB keys: billing_setting.billing_mode, billing_setting.billing_expr
type BillingSetting struct {
	BillingMode billingTable `json:"billing_mode"`
	BillingExpr billingTable `json:"billing_expr"`
}

var billingSetting = BillingSetting{
	BillingMode: newBillingTable(),
	BillingExpr: newBillingTable(),
}

func init() {
	config.GlobalConfig.Register("billing_setting", &billingSetting)
}

// ---------------------------------------------------------------------------
// Read accessors (hot path, must be fast)
// ---------------------------------------------------------------------------

func GetBillingMode(model string) string {
	if mode, ok := billingSetting.BillingMode.snapshot()[model]; ok {
		return mode
	}
	return BillingModeRatio
}

func GetBillingExpr(model string) (string, bool) {
	expr, ok := billingSetting.BillingExpr.snapshot()[model]
	return expr, ok
}

// ---------------------------------------------------------------------------
// Smoke test (called externally for validation before save)
// ---------------------------------------------------------------------------

func SmokeTestExpr(exprStr string) error {
	return smokeTestExpr(exprStr)
}

func smokeTestExpr(exprStr string) error {
	vectors := []billingexpr.TokenParams{
		{P: 0, C: 0},
		{P: 1000, C: 1000},
		{P: 100000, C: 100000},
		{P: 1000000, C: 1000000},
	}
	requests := []billingexpr.RequestInput{
		{},
		{
			Headers: map[string]string{
				"anthropic-beta": "fast-mode-2026-02-01",
			},
			Body: []byte(`{"service_tier":"fast","stream_options":{"include_usage":true},"messages":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`),
		},
	}

	for _, v := range vectors {
		for _, request := range requests {
			if err := validateSmokeTestResult(exprStr, v, request); err != nil {
				return err
			}
		}
	}

	// A time-based expression may hide an invalid branch until its time window or
	// weekday becomes active. Cover a full Beijing week when weekday() is used.
	usesTimeOfDay := strings.Contains(exprStr, "hour(") || strings.Contains(exprStr, "minute(")
	usesWeekday := strings.Contains(exprStr, "weekday(")
	if usesTimeOfDay || usesWeekday {
		beijing := time.FixedZone("Asia/Shanghai", 8*60*60)
		weekStart := time.Date(2026, time.January, 5, 0, 0, 0, 0, beijing) // Monday
		allDimensions := billingexpr.TokenParams{
			P: 1000, C: 1000, CR: 100, CC: 100, CC1h: 100,
			Img: 100, ImgO: 100, AI: 100, AO: 100,
		}
		daysToCheck := 1
		if usesWeekday {
			daysToCheck = 7
		}
		minutesToCheck := 1
		if usesTimeOfDay {
			minutesToCheck = 24 * 60
		}
		for dayOffset := 0; dayOffset < daysToCheck; dayOffset++ {
			dayStart := weekStart.AddDate(0, 0, dayOffset)
			for minuteOfDay := 0; minuteOfDay < minutesToCheck; minuteOfDay++ {
				at := dayStart.Add(time.Duration(minuteOfDay) * time.Minute)
				request := requestInputAt(at)
				if err := validateSmokeTestResult(exprStr, allDimensions, request); err != nil {
					return fmt.Errorf(
						"Beijing %s %02d:%02d: %w",
						at.Weekday(), minuteOfDay/60, minuteOfDay%60, err,
					)
				}
			}
		}
	}
	return nil
}

func requestInputAt(at time.Time) billingexpr.RequestInput {
	return billingexpr.RequestInput{EvaluationTimeUnixMilli: at.UnixMilli()}
}

func validateSmokeTestResult(exprStr string, params billingexpr.TokenParams, request billingexpr.RequestInput) error {
	result, _, err := billingexpr.RunExprWithRequest(exprStr, params, request)
	if err != nil {
		return fmt.Errorf("vector {p=%g, c=%g}: run failed: %w", params.P, params.C, err)
	}
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return fmt.Errorf("vector {p=%g, c=%g}: result %f is not finite", params.P, params.C, result)
	}
	if result < 0 {
		return fmt.Errorf("vector {p=%g, c=%g}: result %f < 0", params.P, params.C, result)
	}
	return nil
}
