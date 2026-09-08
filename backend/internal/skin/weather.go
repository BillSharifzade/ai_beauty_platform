package skin

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Weather is what the sky is doing over the shop today.
//
// Read from Open-Meteo (no key, no account) for Dushanbe, cached for half an
// hour. The routine does not change because of it; the tips beside the
// routine do — SPF on a high-UV day, more water on a dry one.
type Weather struct {
	Place     string    `json:"place"`
	TempC     float64   `json:"temp_c"`
	Humidity  float64   `json:"humidity"`
	UVIndex   float64   `json:"uv_index"`
	UVMax     float64   `json:"uv_max"`
	Code      int       `json:"code"`
	Text      string    `json:"text"`
	FetchedAt time.Time `json:"fetched_at"`
}

// Tip is one thing today's weather or season suggests. A statement about
// products and conditions, never about the person.
type Tip struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

const (
	dushanbeLat = 38.5598
	dushanbeLon = 68.7870
	weatherTTL  = 30 * time.Minute
)

var (
	weatherMu     sync.Mutex
	weatherCached *Weather
)

// CurrentWeather returns the cached reading, fetching when it is stale.
// Failure returns the last good reading, or an error only when there has
// never been one.
func CurrentWeather(ctx context.Context) (*Weather, error) {
	weatherMu.Lock()
	defer weatherMu.Unlock()

	if weatherCached != nil && time.Since(weatherCached.FetchedAt) < weatherTTL {
		return weatherCached, nil
	}

	w, err := fetchWeather(ctx)
	if err != nil {
		if weatherCached != nil {
			return weatherCached, nil
		}
		return nil, err
	}
	weatherCached = w
	return w, nil
}

func fetchWeather(ctx context.Context) (*Weather, error) {
	url := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f"+
			"&current=temperature_2m,relative_humidity_2m,uv_index,weather_code"+
			"&daily=uv_index_max&forecast_days=1&timezone=Asia%%2FDushanbe",
		dushanbeLat, dushanbeLon)

	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("weather: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("weather: status %d", resp.StatusCode)
	}

	var body struct {
		Current struct {
			Temp     float64 `json:"temperature_2m"`
			Humidity float64 `json:"relative_humidity_2m"`
			UV       float64 `json:"uv_index"`
			Code     int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			UVMax []float64 `json:"uv_index_max"`
		} `json:"daily"`
	}
	if err := json.UnmarshalRead(resp.Body, &body); err != nil {
		return nil, fmt.Errorf("weather: decode: %w", err)
	}

	w := &Weather{
		Place:     "Душанбе",
		TempC:     body.Current.Temp,
		Humidity:  body.Current.Humidity,
		UVIndex:   body.Current.UV,
		Code:      body.Current.Code,
		Text:      weatherText(body.Current.Code),
		FetchedAt: time.Now(),
	}
	if len(body.Daily.UVMax) > 0 {
		w.UVMax = body.Daily.UVMax[0]
	}
	return w, nil
}

// weatherText names a WMO weather code in a word or two.
func weatherText(code int) string {
	switch {
	case code == 0:
		return "ясно"
	case code <= 2:
		return "малооблачно"
	case code == 3:
		return "пасмурно"
	case code == 45 || code == 48:
		return "туман"
	case code >= 51 && code <= 67:
		return "дождь"
	case code >= 71 && code <= 77:
		return "снег"
	case code >= 80 && code <= 82:
		return "ливень"
	case code >= 95:
		return "гроза"
	}
	return "переменно"
}

// Tips reads the weather and the calendar and says what they mean for a
// routine. Each rule is a claim about conditions and products.
func Tips(w *Weather, now time.Time) []Tip {
	var out []Tip

	if w != nil {
		switch {
		case w.UVMax >= 6:
			out = append(out, Tip{Kind: "spf", Text: fmt.Sprintf(
				"УФ-индекс сегодня до %.0f — SPF 30+ утром последним слоем и обновление каждые 2 часа на улице.", w.UVMax)})
		case w.UVMax >= 3:
			out = append(out, Tip{Kind: "spf", Text: fmt.Sprintf(
				"УФ умеренный (%.0f) — SPF утром достаточно, обновляйте при долгом солнце.", w.UVMax)})
		default:
			out = append(out, Tip{Kind: "spf", Text: "УФ низкий — SPF по привычке утром, обновлять не обязательно."})
		}

		if w.Humidity > 0 && w.Humidity < 30 {
			out = append(out, Tip{Kind: "hydrate", Text: fmt.Sprintf(
				"Воздух сухой (%.0f%%) — тонер или увлажняющая сыворотка перед кремом, крем не пропускать.", w.Humidity)})
		}
		if w.TempC >= 32 {
			out = append(out, Tip{Kind: "light", Text: "Жарко — лёгкие текстуры: гель или флюид вместо плотного крема, вечером обязательное очищение."})
		}
		if w.TempC <= 5 {
			out = append(out, Tip{Kind: "cold", Text: "Холодно — плотный крем за 30 минут до выхода, бальзам для губ с собой."})
		}
	}

	switch now.Month() {
	case time.December, time.January, time.February:
		out = append(out, Tip{Kind: "season", Text: "Зимой кожа теряет воду быстрее: кислоты реже, увлажнение чаще."})
	case time.June, time.July, time.August:
		out = append(out, Tip{Kind: "season", Text: "Летом ретинол и кислоты — только вечером, и SPF без пропусков."})
	}

	if now.Hour() >= 19 {
		out = append(out, Tip{Kind: "evening", Text: "Вечер — время очищения и актива, если он в плане; SPF уже не нужен."})
	}

	return out
}
