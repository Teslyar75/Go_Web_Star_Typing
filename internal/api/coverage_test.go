package api_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

// stage23Routes — маршруты эталона Wed_Star_Typing_Version, перенесённые на Stage 2–3.
const stage23Routes = `GET /api/achievements
POST /api/achievements
POST /api/achievements/check
GET /api/achievements/data
PUT /api/achievements/rating
GET /api/courses/partners
POST /api/courses/partners
DELETE /api/courses/partners/{partner_id}
POST /api/english/asr
GET /api/english/asr/status
POST /api/english/attempt
POST /api/english/book/grade
GET /api/english/book/hub
GET /api/english/book/queue
POST /api/english/book/speech
POST /api/english/book/sync
GET /api/english/cefr/counts
GET /api/english/cefr/levels
GET /api/english/cefr/{level}
POST /api/english/ensure-word
POST /api/english/from-book
POST /api/english/grammar/check
GET /api/english/grammar/index
GET /api/english/grammar/lessons/{unit_id}
GET /api/english/hub-stats
GET /api/english/journal
POST /api/english/known
GET /api/english/lists
POST /api/english/lists
DELETE /api/english/lists/{list_id}
GET /api/english/lists/{list_id}/words
POST /api/english/lists/{list_id}/words
DELETE /api/english/lists/{list_id}/words/{word_id}
GET /api/english/log
GET /api/english/lookup
POST /api/english/mark
POST /api/english/missions/start
POST /api/english/move
GET /api/english/phrasal-verbs
GET /api/english/phrasal-verbs/known
POST /api/english/phrasal-verbs/known
POST /api/english/phrasal-verbs/rep-target
POST /api/english/phrasal-verbs/reps
GET /api/english/phrasal-verbs/search
GET /api/english/phrasal-verbs/{verb}
GET /api/english/practice/count
GET /api/english/practice/pack
GET /api/english/practice/tasks
POST /api/english/practice/tasks
DELETE /api/english/practice/tasks/{task_id}
GET /api/english/practice/tasks/{task_id}
PUT /api/english/practice/tasks/{task_id}
POST /api/english/practice/tasks/{task_id}/attempt
GET /api/english/practice/tasks/{task_id}/events
GET /api/english/practice/tasks/{task_id}/exercise
GET /api/english/progress
POST /api/english/review
GET /api/english/scan
POST /api/english/seed
GET /api/english/set/{set_id}
GET /api/english/sets
GET /api/english/settings
PUT /api/english/settings
GET /api/english/verbs
POST /api/english/verbs/mark
GET /api/english/verbs/marks
POST /api/english/verbs/progress
POST /api/english/verbs/score
GET /api/english/verbs/scores
GET /api/english/verbs/{lemma}
GET /api/english/verbs/{lemma}/conjugation
GET /api/english/warehouse
POST /api/english/warehouse/attempt
GET /api/english/warehouse/cards
POST /api/english/warehouse/goal
POST /api/english/warehouse/move
POST /api/english/warehouse/quality
POST /api/english/warehouse/quality/goal
POST /api/english/warehouse/select
GET /api/english/word-formation
POST /api/english/word-formation/known
POST /api/english/word-formation/rep
POST /api/english/word-formation/target
GET /api/english/word-of-day
POST /api/english/word/my-tr
POST /api/english/word/to-review
GET /api/english/words
GET /api/english/words/{word_id}
GET /api/i18n/{code}
POST /api/integration/desktop-ticket
GET /api/integration/path
POST /api/integration/path
GET /api/integration/sync
POST /api/integration/sync
POST /api/journal
GET /api/journal/days
GET /api/languages
GET /api/languages/{code}
POST /api/languages/{code}/book/grade
GET /api/languages/{code}/book/hub
GET /api/languages/{code}/book/queue
POST /api/languages/{code}/book/speech
POST /api/languages/{code}/book/sync
GET /api/languages/{code}/cefr/levels
GET /api/languages/{code}/cefr/{level}
GET /api/languages/{code}/drills
GET /api/languages/{code}/drills/{name}
POST /api/languages/{code}/drills/{name}/answer
POST /api/languages/{code}/grammar/check
GET /api/languages/{code}/grammar/lessons
GET /api/languages/{code}/grammar/lessons/{lesson_id}
GET /api/languages/{code}/grammar/levels
GET /api/languages/{code}/grammar/tables
POST /api/languages/{code}/known
GET /api/languages/{code}/lists
POST /api/languages/{code}/lists
DELETE /api/languages/{code}/lists/{list_id}
GET /api/languages/{code}/lists/{list_id}/words
POST /api/languages/{code}/lists/{list_id}/words
DELETE /api/languages/{code}/lists/{list_id}/words/{slug}
GET /api/languages/{code}/lookup
POST /api/languages/{code}/mark
GET /api/languages/{code}/overview
GET /api/languages/{code}/path
GET /api/languages/{code}/path/{level}/{n}
GET /api/languages/{code}/path/{level}/{n}/card
POST /api/languages/{code}/path/{level}/{n}/result
POST /api/languages/{code}/practice
POST /api/languages/{code}/practice/answer
GET /api/languages/{code}/progress
GET /api/languages/{code}/reading/queue
POST /api/languages/{code}/reading/record
GET /api/languages/{code}/reading/sentences/{slug}
GET /api/languages/{code}/review
POST /api/languages/{code}/review
GET /api/languages/{code}/sets
GET /api/languages/{code}/sets/{set_id}
POST /api/languages/{code}/settings
GET /api/languages/{code}/warehouse
POST /api/languages/{code}/warehouse/attempt
GET /api/languages/{code}/warehouse/cards
POST /api/languages/{code}/warehouse/move
GET /api/languages/{code}/word-of-day
GET /api/languages/{code}/words/{slug}
POST /api/localize
GET /api/lounge/scores
POST /api/lounge/scores
GET /api/lounge/trainers/{trainer}/lessons
GET /api/lounge/trainers/{trainer}/lessons/{lesson_id}
POST /api/lounge/trainers/{trainer}/lessons/{lesson_id}/done
GET /api/lounge/trainers/{trainer}/progress
GET /api/lounge/trainers/{trainer}/references
GET /api/missions
GET /api/missions/drills
POST /api/missions/drills/{mission_id}/complete
POST /api/missions/drills/{mission_id}/start
GET /api/missions/key-errors
POST /api/missions/repair/start
POST /api/missions/{mission_id}/claim
POST /api/portal/mt-sync
PUT /api/portal/mt-user
POST /api/portal/results
POST /api/portal/started
GET /api/portal/stats
GET /api/quotes/daily
GET /api/quotes/translate
POST /api/texts
POST /api/texts/bilingual
POST /api/texts/extract
POST /api/texts/glue-fix
POST /api/texts/pdf/import
POST /api/texts/pdf/preview
POST /api/texts/prepare-text
POST /api/texts/upload
GET /api/texts/{text_id}
GET /api/texts/{text_id}/content
GET /api/texts/{text_id}/prepared
POST /api/texts/{text_id}/prepared
GET /api/texts/{text_id}/segments
GET /api/typing-cards/{code}
GET /api/ui-languages`

func TestStage23Coverage(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	for _, line := range strings.Split(stage23Routes, "\n") {
		method, path, _ := strings.Cut(line, " ")
		if !api.Handles(method, param.ReplaceAllString(path, "1")) {
			t.Errorf("not handled: %s", line)
		}
	}
}

const stage46Routes = `POST /api/speedread/results
GET /api/speedread/results
GET /api/reader/word-tr
POST /api/reader/word-tr-batch
POST /api/reader/translate
GET /api/reader/translate/status
GET /api/reader/{text_id}/bilingual
GET /api/radio/nowplaying
GET /api/radio/stations/top
GET /api/radio/stations/search
GET /api/radio/meta/countries
GET /api/radio/meta/languages
GET /api/radio/meta/tags
GET /api/radio/favs
PUT /api/radio/favs
GET /api/lounge/terminal/{kind}/state
GET /api/lounge/terminal/{kind}/reference
POST /api/lounge/terminal/{kind}/exec
POST /api/lounge/terminal/{kind}/reset
GET /api/lab/visual
GET /api/lab/fragment
GET /api/lab/neighborhood
POST /api/lab/snapshot
GET /api/lab/snapshot/{token}
DELETE /api/lab/snapshot/{token}
GET /api/lab/snapshot-stream
GET /api/lab/meta
GET /api/terraformer
PUT /api/terraformer/blueprint
PUT /api/terraformer/choice`

func TestStage46Coverage(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	for _, line := range strings.Split(stage46Routes, "\n") {
		method, path, _ := strings.Cut(line, " ")
		sample := path
		switch {
		case strings.Contains(path, "{kind}"):
			sample = param.ReplaceAllString(path, "linux")
		default:
			sample = param.ReplaceAllString(path, "1")
		}
		if !api.Handles(method, sample) {
			t.Errorf("not handled: %s", line)
		}
	}
}
