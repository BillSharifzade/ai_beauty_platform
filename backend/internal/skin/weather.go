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

	// The WHO reading of the day's peak: low, moderate, high, very_high,
	// extreme — and what it means for skin, in words.
	UVLevel  string `json:"uv_level"`
	UVAdvice string `json:"uv_advice"`
	// The hours the sun is worth protecting against today (UV ≥ 3), as the
	// forecast says: «11:00–17:00». Empty when it never gets there.
	UVHours string `json:"uv_hours,omitempty"`
	// Stale says this is the last good reading, kept because the fetch
	// failed; Source names where it came from.
	Stale  bool   `json:"stale,omitempty"`
	Source string `json:"source"`
}

// UVLevel is the WHO scale over the day's peak.
func UVLevel(uv float64) (level, advice string) {
	switch {
	case uv < 3:
		return "low", "УФ низкий: SPF по привычке утром, обновлять не обязательно."
	case uv < 6:
		return "moderate", "УФ умеренный: SPF 30 утром достаточно, обновляйте при долгом солнце."
	case uv < 8:
		return "high", "УФ высокий: SPF 30+ последним слоем и обновление каждые 2 часа на улице, в полдень — тень."
	case uv < 11:
		return "very_high", "УФ очень высокий: SPF 50, головной убор, обновлять каждые 2 часа; кислоты и ретинол только вечером."
	default:
		return "extreme", "УФ экстремальный: SPF 50+, минимум солнца с 11 до 16, обновлять каждые 1,5–2 часа."
	}
}

// Location is where the reading is for. Zero means the shop's city.
type Location struct {
	Lat, Lon float64
	Place    string
}

func (l Location) key() string { return fmt.Sprintf("%.2f,%.2f", l.Lat, l.Lon) }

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
	weatherMu    sync.Mutex
	weatherCache = map[string]*Weather{}
)

// CurrentWeather returns the cached reading, fetching when it is stale.
// Failure returns the last good reading, or an error only when there has
// never been one.
func CurrentWeather(ctx context.Context) (*Weather, error) {
	return WeatherAt(ctx, Location{})
}

// WeatherAt returns the reading for a place, cached per place for half an
// hour; a failed fetch hands back the last good reading marked stale rather
// than nothing, because «нет данных» on a sunny day is worse than a reading
// from thirty minutes ago.
func WeatherAt(ctx context.Context, loc Location) (*Weather, error) {
	if loc.Lat == 0 && loc.Lon == 0 {
		loc = Location{Lat: dushanbeLat, Lon: dushanbeLon, Place: "Душанбе"}
	}
	if loc.Place == "" {
		loc.Place = "ваше место"
	}
	weatherMu.Lock()
	defer weatherMu.Unlock()
	key := loc.key()
	if cached := weatherCache[key]; cached != nil && time.Since(cached.FetchedAt) < weatherTTL {
		return cached, nil
	}
	w, err := fetchWeather(ctx, loc)
	if err != nil {
		if cached := weatherCache[key]; cached != nil {
			stale := *cached
			stale.Stale = true
			return &stale, nil
		}
		return nil, err
	}
	weatherCache[key] = w
	return w, nil
}

func fetchWeather(ctx context.Context, loc Location) (*Weather, error) {
	url := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f"+
			"&current=temperature_2m,relative_humidity_2m,uv_index,weather_code"+
			"&hourly=uv_index&daily=uv_index_max&forecast_days=1&timezone=auto",
		loc.Lat, loc.Lon)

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
		Hourly struct {
			Time []string  `json:"time"`
			UV   []float64 `json:"uv_index"`
		} `json:"hourly"`
	}
	if err := json.UnmarshalRead(resp.Body, &body); err != nil {
		return nil, fmt.Errorf("weather: decode: %w", err)
	}

	w := &Weather{
		Place:     loc.Place,
		Source:    "Open-Meteo",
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
	// The current reading is the honest floor of the peak.
	if w.UVIndex > w.UVMax {
		w.UVMax = w.UVIndex
	}
	w.UVLevel, w.UVAdvice = UVLevel(w.UVMax)
	w.UVHours = uvHours(body.Hourly.Time, body.Hourly.UV)
	return w, nil
}

// uvHours is the span of the day with UV ≥ 3, «11:00–17:00», from the
// hourly forecast; "" when the sun never gets there.
func uvHours(times []string, uv []float64) string {
	first, last := "", ""
	for i, t := range times {
		if i >= len(uv) || uv[i] < 3 || len(t) < 16 {
			continue
		}
		hh := t[11:16]
		if first == "" {
			first = hh
		}
		last = hh
	}
	if first == "" {
		return ""
	}
	return first + "–" + last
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
		_, advice := UVLevel(w.UVMax)
		text := fmt.Sprintf("УФ-индекс сегодня до %.0f. %s", w.UVMax, advice)
		if w.UVHours != "" && w.UVMax >= 3 {
			text += fmt.Sprintf(" Солнце активно %s.", w.UVHours)
		}
		out = append(out, Tip{Kind: "spf", Text: text})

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
