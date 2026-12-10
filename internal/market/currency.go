package market

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultMarketPriceIncrement = 0.01
	minimumMarketFeeUSD         = 0.01
	minimumMarketFeeParts       = 3
)

var supportedMarketCurrencies = []MarketCurrency{
	{Code: "USD", SteamCurrencyID: 1, DefaultCountry: "US", PricePrefix: "$"},
	{Code: "EUR", SteamCurrencyID: 3, DefaultCountry: "DE", PriceSuffix: "€"},
	{Code: "GBP", SteamCurrencyID: 2, DefaultCountry: "GB", PricePrefix: "£"},
	{Code: "PHP", SteamCurrencyID: 12, DefaultCountry: "PH", PricePrefix: "₱"},
	{Code: "JPY", SteamCurrencyID: 8, DefaultCountry: "JP", PricePrefix: "¥"},
	{Code: "KRW", SteamCurrencyID: 16, DefaultCountry: "KR", PricePrefix: "₩"},
	{Code: "CNY", SteamCurrencyID: 23, DefaultCountry: "CN", PricePrefix: "¥"},
	{Code: "INR", SteamCurrencyID: 24, DefaultCountry: "IN", PricePrefix: "₹"},
	{Code: "IDR", SteamCurrencyID: 10, DefaultCountry: "ID", PricePrefix: "Rp"},
	{Code: "THB", SteamCurrencyID: 14, DefaultCountry: "TH", PricePrefix: "฿"},
	{Code: "VND", SteamCurrencyID: 15, DefaultCountry: "VN", PriceSuffix: "₫"},
	{Code: "BRL", SteamCurrencyID: 7, DefaultCountry: "BR", PricePrefix: "R$"},
	{Code: "PLN", SteamCurrencyID: 6, DefaultCountry: "PL", PriceSuffix: "zł"},
	{Code: "CAD", SteamCurrencyID: 20, DefaultCountry: "CA", PricePrefix: "CDN$ "},
	{Code: "AUD", SteamCurrencyID: 21, DefaultCountry: "AU", PricePrefix: "A$ "},
	{Code: "CLP", SteamCurrencyID: 25, DefaultCountry: "CL", PricePrefix: "CLP$ "},
	{Code: "RUB", SteamCurrencyID: 5, DefaultCountry: "RU", PriceSuffix: " ₽"},
}

var supportedMarketRegions = []MarketRegion{
	{CountryCode: "TR", Name: "Türkiye/MENA", CurrencyCode: "USD"},
	{CountryCode: "US", Name: "United States", CurrencyCode: "USD"},
	{CountryCode: "DE", Name: "Germany", CurrencyCode: "EUR"},
	{CountryCode: "FR", Name: "France", CurrencyCode: "EUR"},
	{CountryCode: "IT", Name: "Italy", CurrencyCode: "EUR"},
	{CountryCode: "ES", Name: "Spain", CurrencyCode: "EUR"},
	{CountryCode: "NL", Name: "Netherlands", CurrencyCode: "EUR"},
	{CountryCode: "AT", Name: "Austria", CurrencyCode: "EUR"},
	{CountryCode: "BE", Name: "Belgium", CurrencyCode: "EUR"},
	{CountryCode: "PT", Name: "Portugal", CurrencyCode: "EUR"},
	{CountryCode: "FI", Name: "Finland", CurrencyCode: "EUR"},
	{CountryCode: "IE", Name: "Ireland", CurrencyCode: "EUR"},
	{CountryCode: "GB", Name: "United Kingdom", CurrencyCode: "GBP"},
	{CountryCode: "PH", Name: "Philippines", CurrencyCode: "PHP"},
	{CountryCode: "JP", Name: "Japan", CurrencyCode: "JPY"},
	{CountryCode: "KR", Name: "South Korea", CurrencyCode: "KRW"},
	{CountryCode: "CN", Name: "China", CurrencyCode: "CNY"},
	{CountryCode: "IN", Name: "India", CurrencyCode: "INR"},
	{CountryCode: "ID", Name: "Indonesia", CurrencyCode: "IDR"},
	{CountryCode: "TH", Name: "Thailand", CurrencyCode: "THB"},
	{CountryCode: "VN", Name: "Vietnam", CurrencyCode: "VND"},
	{CountryCode: "BR", Name: "Brazil", CurrencyCode: "BRL"},
	{CountryCode: "PL", Name: "Poland", CurrencyCode: "PLN"},
	{CountryCode: "CA", Name: "Canada", CurrencyCode: "CAD"},
	{CountryCode: "AU", Name: "Australia", CurrencyCode: "AUD"},
	{CountryCode: "CL", Name: "Chile", CurrencyCode: "CLP"},
	{CountryCode: "RU", Name: "Russia", CurrencyCode: "RUB"},
}

var marketSelection = struct {
	sync.RWMutex
	scope MarketScope
}{scope: defaultMarketScope()}

func defaultMarketScope() MarketScope {
	scope, ok := marketScopeFor("USD", "US")
	if !ok {
		panic("USD/US market scope is not configured")
	}
	return scope
}

func marketScopeFor(currencyCode string, countryCode string) (MarketScope, bool) {
	currency, ok := marketCurrencyForCode(currencyCode)
	if !ok {
		return MarketScope{}, false
	}
	region, ok := marketRegionForCurrency(currency.Code, countryCode)
	if !ok {
		return MarketScope{}, false
	}
	return MarketScope{Currency: currency, Region: region}, true
}

func marketCurrencyForCode(code string) (MarketCurrency, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, currency := range supportedMarketCurrencies {
		if currency.Code == code {
			return withMarketCurrencyDefaults(currency), true
		}
	}
	return MarketCurrency{}, false
}

func marketCurrencyForSteamID(currencyID int) (MarketCurrency, bool) {
	for _, currency := range supportedMarketCurrencies {
		if currency.SteamCurrencyID == currencyID {
			return withMarketCurrencyDefaults(currency), true
		}
	}
	return MarketCurrency{}, false
}

func withMarketCurrencyDefaults(currency MarketCurrency) MarketCurrency {
	if currency.PriceIncrement <= 0 {
		currency.PriceIncrement = marketPriceIncrement(currency.Code)
	}
	if currency.MinListingPrice <= 0 {
		currency.MinListingPrice = marketMinListingPrice(currency)
	}
	return currency
}

func marketMinListingPrice(currency MarketCurrency) float64 {
	rate, ok := configuredExchangeRate(currency.Code)
	if !ok && currency.MinListingPrice > 0 {
		return currency.MinListingPrice
	}
	if !ok {
		rate = 1
	}
	increment := marketCurrencyPriceIncrement(currency)
	fee := roundToMarketIncrement(minimumMarketFeeUSD*rate, increment)
	if fee <= 0 {
		fee = increment
	}
	return roundToMarketIncrement(fee*minimumMarketFeeParts, increment)
}

func marketCurrencyPriceIncrement(currency MarketCurrency) float64 {
	if currency.PriceIncrement > 0 {
		return currency.PriceIncrement
	}
	return marketPriceIncrement(currency.Code)
}

func marketPriceIncrement(currencyCode string) float64 {
	switch strings.ToUpper(strings.TrimSpace(currencyCode)) {
	case "JPY", "IDR", "CLP":
		return 1
	case "KRW":
		return 10
	case "VND":
		return 500
	default:
		return defaultMarketPriceIncrement
	}
}

func roundToMarketIncrement(value float64, increment float64) float64 {
	if value <= 0 {
		return 0
	}
	if increment <= 0 {
		increment = defaultMarketPriceIncrement
	}
	rounded := math.Round(value/increment) * increment
	if rounded < increment {
		rounded = increment
	}
	if increment < 1 {
		return math.Round(rounded*100) / 100
	}
	return math.Round(rounded)
}

func marketRegionForCurrency(currencyCode string, countryCode string) (MarketRegion, bool) {
	currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
	countryCode = strings.ToUpper(strings.TrimSpace(countryCode))
	for _, region := range supportedMarketRegions {
		if region.CurrencyCode == currencyCode && region.CountryCode == countryCode {
			return region, true
		}
	}
	return MarketRegion{}, false
}

func marketRegionsForCurrency(currencyCode string) []MarketRegion {
	currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
	regions := make([]MarketRegion, 0, 10)
	for _, region := range supportedMarketRegions {
		if region.CurrencyCode == currencyCode {
			regions = append(regions, region)
		}
	}
	return regions
}

func currentMarketScope() MarketScope {
	marketSelection.RLock()
	defer marketSelection.RUnlock()
	return marketSelection.scope
}

func setMarketScope(currencyCode string, countryCode string) (MarketScope, bool) {
	scope, ok := marketScopeFor(currencyCode, countryCode)
	if !ok {
		return MarketScope{}, false
	}
	marketSelection.Lock()
	marketSelection.scope = scope
	marketSelection.Unlock()
	return scope, true
}

func selectMarketCurrency(currencyCode string) (MarketScope, bool, bool) {
	currency, ok := marketCurrencyForCode(currencyCode)
	if !ok {
		return MarketScope{}, false, false
	}

	current := currentMarketScope()
	countryCode := current.Region.CountryCode
	if _, ok := marketRegionForCurrency(currency.Code, countryCode); !ok {
		countryCode = currency.DefaultCountry
	}
	scope, ok := setMarketScope(currency.Code, countryCode)
	if !ok {
		return MarketScope{}, false, false
	}
	return scope, scope != current, true
}

func selectMarketRegion(currencyCode string, countryCode string) (MarketScope, bool, bool) {
	current := currentMarketScope()
	scope, ok := setMarketScope(currencyCode, countryCode)
	if !ok {
		return MarketScope{}, false, false
	}
	return scope, scope != current, true
}

func marketScopeFromSettings(currencyCode string, countryCode string) MarketScope {
	if scope, ok := marketScopeFor(currencyCode, countryCode); ok {
		return scope
	}
	return defaultMarketScope()
}

func marketScopeKey(scope MarketScope) string {
	return scope.Currency.Code + ":" + scope.Region.CountryCode
}

func marketCacheKey(scope MarketScope, marketHashName string) string {
	return marketScopeKey(scope) + ":" + marketHashName
}

func parseMarketCacheKey(key string) (MarketScope, string, bool) {
	parts := strings.SplitN(key, ":", 3)
	if len(parts) != 3 || parts[2] == "" {
		return MarketScope{}, "", false
	}
	scope, ok := marketScopeFor(parts[0], parts[1])
	if !ok {
		return MarketScope{}, "", false
	}
	return scope, parts[2], true
}

func formatMarketScope(scope MarketScope) string {
	return fmt.Sprintf("%s — %s", scope.Currency.Code, scope.Region.Name)
}

func marketCurrencyMenuLabel(currency MarketCurrency, selectedScope MarketScope) string {
	region, ok := marketRegionForCurrency(currency.Code, currency.DefaultCountry)
	if !ok {
		return currency.Code
	}
	if currency.Code == selectedScope.Currency.Code {
		region = selectedScope.Region
	}
	return fmt.Sprintf("%s — %s", currency.Code, region.Name)
}

func hasAdditionalRegionSelection(currency MarketCurrency) bool {
	return currency.Code == "EUR"
}

var fallbackExchangeRates = map[string]float64{
	"USD": 1.0,
	"EUR": 0.92,
	"GBP": 0.79,
	"PHP": 58.5,
	"JPY": 155.0,
	"KRW": 1380.0,
	"CNY": 7.25,
	"INR": 83.5,
	"IDR": 16400.0,
	"THB": 36.7,
	"VND": 25400.0,
	"BRL": 5.4,
	"PLN": 4.0,
	"CAD": 1.37,
	"AUD": 1.50,
	"CLP": 940.0,
	"RUB": 80.0,
}

var (
	exchangeRateCache = make(map[string]float64)
	exchangeRateMu    sync.RWMutex
)

func getExchangeRate(currencyCode string) float64 {
	if rate, ok := configuredExchangeRate(currencyCode); ok {
		return rate
	}
	return 1.0
}

func configuredExchangeRate(currencyCode string) (float64, bool) {
	currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
	if currencyCode == "" {
		return 0, false
	}
	exchangeRateMu.RLock()
	rate, exists := exchangeRateCache[currencyCode]
	exchangeRateMu.RUnlock()
	if exists && rate > 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0) {
		return rate, true
	}
	if fallbackRate, ok := fallbackExchangeRates[currencyCode]; ok && fallbackRate > 0 {
		return fallbackRate, true
	}
	return 0, false
}

func setExchangeRate(currencyCode string, rate float64) {
	currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return
	}
	exchangeRateMu.Lock()
	exchangeRateCache[currencyCode] = rate
	exchangeRateMu.Unlock()
}

const (
	frankfurterRatesURL = "https://api.frankfurter.dev/v2/rates?base=USD"
	// Tried only when Frankfurter fails. It covers the ECB currencies, so VND, CLP and RUB
	// keep their previous or built-in rate.
	backupRatesURL = "https://allratestoday.com/api/open/latest/USD"
)

func fetchExchangeRatesFromAPI() {
	client := &http.Client{Timeout: 10 * time.Second}

	source := "Frankfurter"
	updated, err := fetchFrankfurterRates(client)
	if err != nil {
		fmt.Printf("[CURRENCY] Failed to fetch exchange rates from Frankfurter: %v\n", err)
		source = "backup source"
		if updated, err = fetchBackupRates(client); err != nil {
			fmt.Printf("[CURRENCY] Failed to fetch exchange rates from backup source: %v\n", err)
			return
		}
	}
	fmt.Printf("[CURRENCY] Successfully updated %d exchange rates from %s\n", updated, source)
}

func fetchFrankfurterRates(client *http.Client) (int, error) {
	var data []struct {
		Base  string  `json:"base"`
		Quote string  `json:"quote"`
		Rate  float64 `json:"rate"`
	}
	if err := getExchangeRateJSON(client, frankfurterRatesURL, &data); err != nil {
		return 0, err
	}
	rates := make(map[string]float64, len(data))
	for _, row := range data {
		if row.Base == "USD" {
			rates[row.Quote] = row.Rate
		}
	}
	return storeExchangeRates(rates)
}

func fetchBackupRates(client *http.Client) (int, error) {
	var data struct {
		Base  string             `json:"base_code"`
		Rates map[string]float64 `json:"rates"`
	}
	if err := getExchangeRateJSON(client, backupRatesURL, &data); err != nil {
		return 0, err
	}
	if data.Base != "USD" {
		return 0, fmt.Errorf("unexpected base currency %q", data.Base)
	}
	return storeExchangeRates(data.Rates)
}

func getExchangeRateJSON(client *http.Client, url string, target any) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(target)
}

func storeExchangeRates(rates map[string]float64) (int, error) {
	updated := 0
	for code, rate := range rates {
		if code == "" || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
			continue
		}
		setExchangeRate(code, rate)
		updated++
	}
	if updated == 0 {
		return 0, fmt.Errorf("no usable exchange rates in response")
	}
	return updated, nil
}
