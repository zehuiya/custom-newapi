package billing_setting

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/require"
)

func isolatedBillingConfig(t *testing.T) *config.ConfigManager {
	t.Helper()
	previous := billingSetting
	t.Cleanup(func() { billingSetting = previous })
	billingSetting = BillingSetting{BillingMode: newBillingTable(), BillingExpr: newBillingTable()}
	manager := config.NewConfigManager()
	manager.Register("billing_setting", &billingSetting)
	return manager
}

func TestZeroValueBillingConfig(t *testing.T) {
	var cfg BillingSetting
	empty, err := config.ConfigToMap(&cfg)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"billing_mode": "null", "billing_expr": "null"}, empty)

	values := map[string]string{"billing_mode": `{"m":"tiered_expr"}`, "billing_expr": `{"m":"p"}`}
	require.NoError(t, config.UpdateConfigFromMap(&cfg, values))
	got, err := config.ConfigToMap(&cfg)
	require.NoError(t, err)
	require.Equal(t, values, got)
}

func TestBillingConfigReload(t *testing.T) {
	manager := isolatedBillingConfig(t)
	const modeKey = "billing_setting.billing_mode"
	const exprKey = "billing_setting.billing_expr"
	initial := map[string]string{
		modeKey: `{"model":"tiered_expr"}`,
		exprKey: `{"model":"p + c"}`,
	}
	require.NoError(t, manager.LoadFromDB(initial))
	require.Equal(t, initial, manager.ExportAllConfigs())
	require.Equal(t, BillingModeTieredExpr, GetBillingMode("model"))

	// A partial decode must not leak into a live table.
	cfg := manager.Get("billing_setting")
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{
		"billing_expr": `{"model":"bad","other":1}`,
	}))
	require.Equal(t, initial, manager.ExportAllConfigs())

	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{
		"billing_expr": `{"other":"c"}`,
	}))
	_, found := GetBillingExpr("model")
	require.False(t, found)
	require.Equal(t, BillingModeTieredExpr, GetBillingMode("model"))
	expr, found := GetBillingExpr("other")
	require.True(t, found)
	require.Equal(t, "c", expr)

	require.NoError(t, manager.LoadFromDB(map[string]string{modeKey: "{}", exprKey: "null"}))
	require.Equal(t, BillingModeRatio, GetBillingMode("model"))
	_, found = GetBillingExpr("other")
	require.False(t, found)
	require.NoError(t, manager.LoadFromDB(initial))
	require.Equal(t, initial, manager.ExportAllConfigs())
}

func TestConcurrentBillingConfigReload(t *testing.T) {
	manager := isolatedBillingConfig(t)
	cfg := manager.Get("billing_setting")
	a := map[string]string{"billing_mode": `{"model":"tiered_expr"}`, "billing_expr": `{"model":"p"}`}
	b := map[string]string{"billing_mode": `{"model":"ratio"}`, "billing_expr": `{"model":"c"}`}
	require.NoError(t, config.UpdateConfigFromMap(cfg, a))

	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, update := range []map[string]string{a, b} {
		wg.Add(1)
		go func(values map[string]string) {
			defer wg.Done()
			<-start
			for i := 0; i < 500; i++ {
				if err := config.UpdateConfigFromMap(cfg, values); err != nil {
					t.Error(err)
					return
				}
			}
		}(update)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 1000; j++ {
				mode := GetBillingMode("model")
				expr, ok := GetBillingExpr("model")
				if !ok || (expr != "p" && expr != "c") || (mode != BillingModeTieredExpr && mode != BillingModeRatio) {
					t.Errorf("incomplete billing update: mode=%q expr=%q found=%t", mode, expr, ok)
					return
				}
				if j%10 == 0 {
					raw := manager.ExportAllConfigs()["billing_setting.billing_expr"]
					if raw != a["billing_expr"] && raw != b["billing_expr"] {
						t.Errorf("incomplete export: %q", raw)
						return
					}
				}
			}
		}()
	}
	close(start)
	wg.Wait()
}
