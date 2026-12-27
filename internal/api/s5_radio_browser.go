package api

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	s5RBUA      = "StarTypingWeb/0.9 (radio-cabin)"
	s5RBTimeout = 12 * time.Second
)

var s5RBKnown = []string{
	"de1.api.radio-browser.info",
	"de2.api.radio-browser.info",
	"nl1.api.radio-browser.info",
	"at1.api.radio-browser.info",
}

func s5RBServers() []string {
	hosts := []string{}
	seen := map[string]bool{}
	if infos, err := net.LookupIP("all.api.radio-browser.info"); err == nil {
		for _, ip := range infos {
			names, err := net.LookupAddr(ip.String())
			if err != nil {
				continue
			}
			for _, name := range names {
				name = strings.TrimSuffix(name, ".")
				if name != "" && !seen[name] {
					seen[name] = true
					hosts = append(hosts, name)
				}
			}
		}
	}
	for _, h := range s5RBKnown {
		if !seen[h] {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		hosts = append(hosts, s5RBKnown...)
	}
	rand.Shuffle(len(hosts), func(i, j int) { hosts[i], hosts[j] = hosts[j], hosts[i] })
	return hosts
}

func s5RBGet(path string, params url.Values) (any, error) {
	q := ""
	if len(params) > 0 {
		clean := url.Values{}
		for k, vs := range params {
			for _, v := range vs {
				if v != "" {
					clean.Set(k, v)
				}
			}
		}
		if enc := clean.Encode(); enc != "" {
			q = "?" + enc
		}
	}
	var last error
	client := &http.Client{Timeout: s5RBTimeout}
	for _, host := range s5RBServers() {
		u := "https://" + host + path + q
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			last = err
			continue
		}
		req.Header.Set("User-Agent", s5RBUA)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != 200 {
			last = fmt.Errorf("status %d", resp.StatusCode)
			continue
		}
		var data any
		if err := json.Unmarshal(body, &data); err != nil {
			last = err
			continue
		}
		return data, nil
	}
	if last == nil {
		last = fmt.Errorf("no radio-browser server")
	}
	return nil, last
}

func s5StationCard(raw M) M {
	tags := strings.ReplaceAll(str(raw["tags"]), ",", " · ")
	name := strings.TrimSpace(str(raw["name"]))
	if name == "" {
		name = "—"
	}
	resolved := str(raw["url_resolved"])
	if resolved == "" {
		resolved = str(raw["url"])
	}
	country := str(raw["country"])
	if country == "" {
		country = str(raw["countrycode"])
	}
	br, _ := strconv.Atoi(str(raw["bitrate"]))
	if br == 0 {
		br = integer(raw["bitrate"])
	}
	if len(tags) > 80 {
		tags = tags[:80]
	}
	return M{
		"stationuuid":  str(raw["stationuuid"]),
		"name":         name,
		"url_resolved": resolved,
		"favicon":      str(raw["favicon"]),
		"country":      country,
		"language":     str(raw["language"]),
		"tags":         tags,
		"bitrate":      br,
	}
}

func s5Cards(data any) []M {
	list, ok := data.([]any)
	if !ok {
		return []M{}
	}
	out := []M{}
	for _, item := range list {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		m := M(raw)
		if str(m["url"]) == "" && str(m["url_resolved"]) == "" {
			continue
		}
		out = append(out, s5StationCard(m))
	}
	return out
}

func s5RBTop(limit int) ([]M, error) {
	data, err := s5RBGet("/json/stations/topvote/"+strconv.Itoa(limit), nil)
	if err != nil {
		return nil, err
	}
	return s5Cards(data), nil
}

func s5RBSearch(name, country, language, tag string, limit int) ([]M, error) {
	c := strings.TrimSpace(country)
	params := url.Values{
		"name":       {strings.TrimSpace(name)},
		"language":   {strings.TrimSpace(language)},
		"tag":        {strings.TrimSpace(tag)},
		"order":      {"clickcount"},
		"reverse":    {"true"},
		"limit":      {strconv.Itoa(limit)},
		"hidebroken": {"true"},
	}
	if len(c) == 2 {
		params.Set("countrycode", strings.ToUpper(c))
	} else if c != "" {
		params.Set("country", c)
	}
	data, err := s5RBGet("/json/stations/search", params)
	if err != nil {
		return nil, err
	}
	return s5Cards(data), nil
}

func s5RBCountries() ([]M, error) {
	data, err := s5RBGet("/json/countries", url.Values{"order": {"stationcount"}, "reverse": {"true"}})
	if err != nil {
		return nil, err
	}
	list, ok := data.([]any)
	if !ok {
		return []M{}, nil
	}
	out := []M{}
	for _, item := range list {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, code := str(raw["name"]), str(raw["iso_3166_1"])
		if name == "" || code == "" {
			continue
		}
		out = append(out, M{"name": name, "code": code})
		if len(out) >= 120 {
			break
		}
	}
	return out, nil
}

func s5RBLanguages() ([]string, error) {
	data, err := s5RBGet("/json/languages", url.Values{"order": {"stationcount"}, "reverse": {"true"}, "limit": {"80"}})
	if err != nil {
		return nil, err
	}
	list, ok := data.([]any)
	if !ok {
		return []string{}, nil
	}
	out := []string{}
	for _, item := range list {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name := str(raw["name"]); name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}

func s5RBTags() ([]string, error) {
	data, err := s5RBGet("/json/tags", url.Values{"order": {"stationcount"}, "reverse": {"true"}, "limit": {"100"}})
	if err != nil {
		return nil, err
	}
	list, ok := data.([]any)
	if !ok {
		return []string{}, nil
	}
	out := []string{}
	for _, item := range list {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := str(raw["name"])
		if name == "" || integer(raw["stationcount"]) <= 5 {
			continue
		}
		out = append(out, name)
		if len(out) >= 100 {
			break
		}
	}
	return out, nil
}
