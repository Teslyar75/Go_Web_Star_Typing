package api

import (
	"encoding/json"
	"time"
)

const (
	s6TfMaxBlueprint = 2_000_000
	s6TfArchiveKeep  = 3
)

var (
	s6TfFreqSets = map[string]string{
		"s1000": "top-1000", "s3000": "top-3000", "s10k": "top-10000", "s20k": "top-20000",
	}
	s6TfCEFR = map[string]bool{
		"a1": true, "a2": true, "b1_1": true, "b1_2": true, "b2_1": true, "b2_2": true, "c1": true, "c2": true,
	}
)

func init() {
	on("GET", "/api/terraformer", s6TfState)
	on("PUT", "/api/terraformer/blueprint", s6TfBlueprint)
	on("PUT", "/api/terraformer/choice", s6TfChoice)
}

func s6TfLevels(c *ctx) (M, error) {
	if err := c.ensureVocab(); err != nil {
		return nil, err
	}
	dev := c.isDev()
	cefrRows, err := c.epCefrLevelInfo("", dev)
	if err != nil {
		return nil, err
	}
	cefr := M{}
	for _, r := range cefrRows {
		cefr[str(r["id"])] = integer(r["pct"])
	}
	freqProg, err := c.enFrequencyProgress(dev)
	if err != nil {
		return nil, err
	}
	freq := M{}
	for rid, sid := range s6TfFreqSets {
		pct := 0
		if row := freqProg[sid]; row != nil {
			pct = integer(row["pct"])
		}
		freq[rid] = pct
	}
	return M{"developer": dev, "unlock_pct": enUnlockPct, "cefr": cefr, "freq": freq}, nil
}

func s6TfState(c *ctx) (any, error) {
	levels, err := s6TfLevels(c)
	if err != nil {
		return nil, err
	}
	var pilotID any
	out := M{
		"developer": levels["developer"], "unlock_pct": levels["unlock_pct"],
		"cefr": levels["cefr"], "freq": levels["freq"],
		"rev": 0, "blueprint": nil, "choice": M{"cefr": "", "freq": ""}, "pilot": nil,
	}
	p := c.opt()
	if p == nil {
		return out, nil
	}
	pilotID = p.ID
	out["pilot"] = pilotID
	row, err := c.row(`SELECT blueprint, rev, cefr, freq FROM terraformer_state WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return out, nil
	}
	out["rev"] = integer(row["rev"])
	out["choice"] = M{"cefr": str(row["cefr"]), "freq": str(row["freq"])}
	if raw := str(row["blueprint"]); raw != "" {
		var bp any
		if json.Unmarshal([]byte(raw), &bp) == nil {
			out["blueprint"] = bp
		}
	}
	return out, nil
}

func s6TfEnsure(c *ctx, pid int64) error {
	row, err := c.row(`SELECT pilot_id FROM terraformer_state WHERE pilot_id=?`, pid)
	if err != nil {
		return err
	}
	if row != nil {
		return nil
	}
	return c.exec(`INSERT INTO terraformer_state(pilot_id, blueprint, rev, cefr, freq) VALUES(?,?,0,'','')`, pid, "")
}

func s6TfBlueprint(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	var body struct {
		Blueprint M    `json:"blueprint"`
		Rev       int  `json:"rev"`
		Archive   bool `json:"archive"`
	}
	if err := c.bind(&body); err != nil {
		return nil, err
	}
	if str(body.Blueprint["kind"]) != "terraformer_trainer" {
		return nil, herr(422, "not a terraformer blueprint")
	}
	raw, err := json.Marshal(body.Blueprint)
	if err != nil {
		return nil, err
	}
	if len(raw) > s6TfMaxBlueprint {
		return nil, herr(413, "blueprint is too large")
	}
	if err := s6TfEnsure(c, p.ID); err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT blueprint, rev FROM terraformer_state WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	if integer(row["rev"]) != body.Rev {
		return nil, herr(409, "blueprint changed in another tab")
	}
	if body.Archive {
		if old := str(row["blueprint"]); old != "" {
			at := time.Now().Format("20060102-150405")
			if err := c.exec(`INSERT INTO terraformer_archive(pilot_id, at, blueprint) VALUES(?,?,?)`, p.ID, at, old); err != nil {
				return nil, err
			}
			extras, err := c.rows(`SELECT id FROM terraformer_archive WHERE pilot_id=? ORDER BY id DESC`, p.ID)
			if err != nil {
				return nil, err
			}
			for i, e := range extras {
				if i < s6TfArchiveKeep {
					continue
				}
				_ = c.exec(`DELETE FROM terraformer_archive WHERE id=?`, e["id"])
			}
		}
	}
	if err := c.exec(`UPDATE terraformer_state SET blueprint=?, rev=rev+1 WHERE pilot_id=?`, string(raw), p.ID); err != nil {
		return nil, err
	}
	row, err = c.row(`SELECT rev FROM terraformer_state WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	return M{"rev": integer(row["rev"])}, nil
}

func s6TfChoice(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	var body struct {
		Robot string `json:"robot"`
	}
	if err := c.bind(&body); err != nil {
		return nil, err
	}
	robot := cut(body.Robot, 16)
	if robot == "" {
		return nil, herr(422, "invalid robot")
	}
	if err := s6TfEnsure(c, p.ID); err != nil {
		return nil, err
	}
	switch {
	case s6TfCEFR[robot]:
		if err := c.exec(`UPDATE terraformer_state SET cefr=? WHERE pilot_id=?`, robot, p.ID); err != nil {
			return nil, err
		}
	case s6TfFreqSets[robot] != "":
		if err := c.exec(`UPDATE terraformer_state SET freq=? WHERE pilot_id=?`, robot, p.ID); err != nil {
			return nil, err
		}
	default:
		return nil, herr(404, "unknown robot")
	}
	row, err := c.row(`SELECT cefr, freq FROM terraformer_state WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	return M{"cefr": str(row["cefr"]), "freq": str(row["freq"])}, nil
}
