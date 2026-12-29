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
POST /api/texts/trim
POST /api/texts/trim-plan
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

// stage79Routes — маршруты эталона Wed_Star_Typing_Version, перенесённые на Stage 7–9.
const stage79Routes = `GET /api/docs
POST /api/docs
GET /api/docs/templates
POST /api/docs/import
GET /api/docs/{doc_id}
PUT /api/docs/{doc_id}
DELETE /api/docs/{doc_id}
POST /api/docs/{doc_id}/restore-trash
DELETE /api/docs/{doc_id}/purge
GET /api/docs/{doc_id}/export
GET /api/docs/{doc_id}/versions
POST /api/docs/{doc_id}/restore
GET /api/slides
POST /api/slides
PUT /api/slides/order
PATCH /api/slides/{slide_id}
DELETE /api/slides/{slide_id}
GET /api/slides/{slide_id}/{kind}
GET /api/slideshow/providers
GET /api/slideshow/images
POST /api/slideshow/unsplash/track
GET /api/quotes/daily
GET /api/quotes/translate
GET /api/comm
GET /api/comm/unread
POST /api/comm
POST /api/comm/read
GET /api/orion/asr/status
POST /api/orion/asr
GET /api/orion/config
PUT /api/orion/mode
POST /api/orion/chat
GET /api/orion/messages
POST /api/orion/remember
DELETE /api/orion/messages
GET /api/orion/archive
GET /api/orion/tasks
POST /api/orion/tasks
POST /api/orion/tasks/{tid}/step
POST /api/orion/tasks/{tid}/finish
GET /api/orion/proposals
POST /api/orion/proposals
GET /api/orion/admin/settings
PUT /api/orion/admin/settings
POST /api/orion/admin/role
GET /api/orion/admin/audit
GET /api/orion/agents
PUT /api/orion/auto-switch
PUT /api/orion/agents/{agent_id}/spare
POST /api/orion/agents
PUT /api/orion/agents/{agent_id}
POST /api/orion/agents/{agent_id}/activate
DELETE /api/orion/agents/{agent_id}
GET /api/orion/health
GET /api/catalog/gutenberg/search
GET /api/catalog/gutenberg/popular
GET /api/catalog/gutenberg/cefr
POST /api/catalog/gutenberg/import
GET /api/catalog/gutenberg/bilingual
POST /api/catalog/gutenberg/bilingual/import
GET /api/catalog/bilinguis/list
POST /api/catalog/bilinguis/import
POST /api/import/preview
POST /api/import/commit
POST /api/import/from-desktop
POST /api/import/push
GET /api/import/export
GET /api/tts/voices
GET /api/tts
GET /api/updates/status
POST /api/updates/apply
GET /api/v1/auth/info
POST /api/v1/auth/register
POST /api/v1/auth/login
GET /api/v1/auth/google/nonce
POST /api/v1/auth/google
POST /api/v1/auth/google/link
POST /api/v1/auth/google/unlink
POST /api/v1/auth/logout
GET /api/v1/auth/sessions
POST /api/v1/auth/sessions/{sid}/revoke
POST /api/v1/auth/link-code
POST /api/v1/auth/link
POST /api/v1/auth/ticket
POST /api/v1/auth/email
POST /api/v1/auth/email/confirm
POST /api/v1/auth/forgot
POST /api/v1/auth/reset
POST /api/v1/auth/password
GET /api/v1/me/summary
GET /api/v1/leaderboard
GET /api/v1/github
POST /api/v1/github/start
POST /api/v1/github/finish
DELETE /api/v1/github
PATCH /api/teacher/pilots/{pilot_id}
GET /api/teacher/groups
POST /api/teacher/groups
PATCH /api/teacher/groups/{group_id}
DELETE /api/teacher/groups/{group_id}
GET /api/teacher/students
GET /api/teacher/groups/{group_id}/students
POST /api/teacher/groups/{group_id}/members
DELETE /api/teacher/groups/{group_id}/members/{pilot_id}
POST /api/teacher/groups/{group_id}/code
GET /api/teacher/mine
POST /api/teacher/groups/{group_id}/share
POST /api/teacher/join
POST /api/teacher/groups/{group_id}/leave
GET /api/teacher/tasks
GET /api/teacher/coverage
GET /api/teacher/overview
POST /api/teacher/groups/{group_id}/assign
PATCH /api/teacher/batches/{batch}
DELETE /api/teacher/batches/{batch}
POST /api/teacher/tasks/{task_id}/review
GET /api/teacher/attention
GET /api/teacher/groups/{group_id}/table
GET /api/teacher/batches/{batch}/report
GET /api/teacher/students/{pilot_id}/report
GET /api/teacher/tasks/{task_id}
POST /api/teacher/students/{pilot_id}/extra
GET /api/teacher/pick
POST /api/teacher/pick
GET /api/teacher/digest
PUT /api/teacher/digest
GET /api/teacher/digest/preview
GET /api/meta
GET /api/guide/content
GET /api/guide/content/{category}
GET /api/guide/parity
POST /api/migrate/pilot
POST /api/migrate/bundle
GET /api/portal
GET /api/portal/
POST /api/portal/creds
POST /api/portal/sync
POST /api/portal/result
GET /api/integration/path
POST /api/integration/path
GET /api/integration/sync
POST /api/integration/sync
POST /api/integration/desktop-ticket`

func TestStage79Coverage(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	for _, line := range strings.Split(stage79Routes, "\n") {
		method, path, _ := strings.Cut(line, " ")
		sample := param.ReplaceAllString(path, "1")
		if strings.Contains(path, "{category}") {
			sample = param.ReplaceAllString(path, "facts")
		}
		if !api.Handles(method, sample) {
			t.Errorf("not handled: %s", line)
		}
	}
}

// wedAPIRoutes — полный список маршрутов эталона Wed_Star_Typing_Version (Stage 1–9).
const wedAPIRoutes = `GET /api/v1/auth/info
POST /api/v1/auth/register
POST /api/v1/auth/login
GET /api/v1/auth/google/nonce
POST /api/v1/auth/google
POST /api/v1/auth/google/link
POST /api/v1/auth/google/unlink
POST /api/v1/auth/logout
GET /api/v1/auth/sessions
POST /api/v1/auth/sessions/{sid}/revoke
POST /api/v1/auth/link-code
POST /api/v1/auth/link
POST /api/v1/auth/ticket
POST /api/v1/auth/email
POST /api/v1/auth/email/confirm
POST /api/v1/auth/forgot
POST /api/v1/auth/reset
POST /api/v1/auth/password
GET /api/v1/me/summary
GET /api/v1/leaderboard
GET /api/achievements
POST /api/achievements/check
POST /api/achievements
PUT /api/achievements/rating
GET /api/achievements/data
GET /api/catalog/gutenberg/search
GET /api/catalog/gutenberg/popular
GET /api/catalog/gutenberg/cefr
POST /api/catalog/gutenberg/import
GET /api/catalog/gutenberg/bilingual
POST /api/catalog/gutenberg/bilingual/import
GET /api/catalog/bilinguis/list
POST /api/catalog/bilinguis/import
GET /api/comm
GET /api/comm/unread
POST /api/comm
POST /api/comm/read
GET /api/courses/partners
POST /api/courses/partners
DELETE /api/courses/partners/{partner_id}
GET /api/docs/templates
GET /api/docs
POST /api/docs
POST /api/docs/import
GET /api/docs/{doc_id}
PUT /api/docs/{doc_id}
DELETE /api/docs/{doc_id}
POST /api/docs/{doc_id}/restore-trash
DELETE /api/docs/{doc_id}/purge
GET /api/docs/{doc_id}/export
GET /api/docs/{doc_id}/versions
POST /api/docs/{doc_id}/restore
GET /api/languages/{code}/drills
GET /api/languages/{code}/drills/{name}
POST /api/languages/{code}/drills/{name}/answer
POST /api/english/seed
GET /api/english/words
GET /api/english/warehouse
POST /api/english/move
POST /api/english/from-book
GET /api/english/progress
GET /api/english/word-of-day
GET /api/english/log
POST /api/english/review
POST /api/english/attempt
GET /api/english/asr/status
POST /api/english/asr
GET /api/english/sets
GET /api/english/lookup
GET /api/english/scan
GET /api/english/words/{word_id}
GET /api/english/set/{set_id}
POST /api/english/mark
POST /api/english/known
POST /api/english/word/my-tr
POST /api/english/word/to-review
GET /api/english/warehouse/cards
POST /api/english/warehouse/move
POST /api/english/warehouse/attempt
POST /api/english/warehouse/select
POST /api/english/warehouse/quality
POST /api/english/warehouse/quality/goal
POST /api/english/warehouse/goal
POST /api/english/missions/start
GET /api/english/lists
POST /api/english/lists
DELETE /api/english/lists/{list_id}
GET /api/english/lists/{list_id}/words
POST /api/english/lists/{list_id}/words
DELETE /api/english/lists/{list_id}/words/{word_id}
GET /api/english/journal
GET /api/english/settings
PUT /api/english/settings
GET /api/english/book/hub
POST /api/english/book/sync
GET /api/english/book/queue
POST /api/english/book/speech
POST /api/english/book/grade
GET /api/english/word-formation
POST /api/english/word-formation/known
POST /api/english/word-formation/rep
POST /api/english/word-formation/target
GET /api/english/hub-stats
GET /api/english/grammar/index
GET /api/english/grammar/lessons/{unit_id}
POST /api/english/grammar/check
GET /api/english/cefr/counts
GET /api/english/cefr/levels
POST /api/english/ensure-word
GET /api/english/cefr/{level}
GET /api/english/verbs
GET /api/english/verbs/scores
GET /api/english/verbs/marks
POST /api/english/verbs/mark
GET /api/english/phrasal-verbs
GET /api/english/phrasal-verbs/search
GET /api/english/phrasal-verbs/known
POST /api/english/phrasal-verbs/known
POST /api/english/phrasal-verbs/reps
POST /api/english/phrasal-verbs/rep-target
GET /api/english/phrasal-verbs/{verb}
POST /api/english/verbs/score
POST /api/english/verbs/progress
GET /api/english/verbs/{lemma}/conjugation
GET /api/english/verbs/{lemma}
POST /api/english/practice/tasks
GET /api/english/practice/tasks
GET /api/english/practice/count
GET /api/english/practice/pack
GET /api/english/practice/tasks/{task_id}/exercise
GET /api/english/practice/tasks/{task_id}
PUT /api/english/practice/tasks/{task_id}
DELETE /api/english/practice/tasks/{task_id}
POST /api/english/practice/tasks/{task_id}/attempt
GET /api/english/practice/tasks/{task_id}/events
GET /api/guide/content
GET /api/guide/content/{category}
GET /api/guide/parity
POST /api/import/preview
POST /api/import/commit
POST /api/import/from-desktop
POST /api/import/push
GET /api/import/export
POST /api/integration/desktop-ticket
GET /api/integration/path
POST /api/integration/path
GET /api/integration/sync
POST /api/integration/sync
POST /api/journal
GET /api/journal/days
GET /api/lab/visual
GET /api/lab/fragment
GET /api/lab/neighborhood
POST /api/lab/snapshot
GET /api/lab/snapshot/{token}
DELETE /api/lab/snapshot/{token}
GET /api/lab/snapshot-stream
GET /api/lab/meta
GET /api/languages/{code}
GET /api/languages/{code}/sets
GET /api/languages/{code}/sets/{set_id}
GET /api/languages/{code}/cefr/levels
GET /api/languages/{code}/cefr/{level}
GET /api/languages/{code}/lookup
GET /api/languages/{code}/words/{slug}
POST /api/languages/{code}/mark
POST /api/languages/{code}/known
POST /api/languages/{code}/practice
POST /api/languages/{code}/practice/answer
GET /api/languages/{code}/word-of-day
GET /api/languages/{code}/review
POST /api/languages/{code}/review
GET /api/languages/{code}/warehouse
GET /api/languages/{code}/warehouse/cards
POST /api/languages/{code}/warehouse/move
POST /api/languages/{code}/warehouse/attempt
GET /api/languages/{code}/grammar/levels
GET /api/languages/{code}/grammar/lessons
GET /api/languages/{code}/grammar/lessons/{lesson_id}
GET /api/languages/{code}/grammar/tables
POST /api/languages/{code}/grammar/check
GET /api/languages/{code}/progress
GET /api/languages/{code}/overview
POST /api/languages/{code}/settings
GET /api/languages/{code}/reading/queue
GET /api/languages/{code}/reading/sentences/{slug}
POST /api/languages/{code}/reading/record
GET /api/languages/{code}/book/hub
POST /api/languages/{code}/book/sync
GET /api/languages/{code}/book/queue
POST /api/languages/{code}/book/speech
POST /api/languages/{code}/book/grade
GET /api/languages/{code}/lists
POST /api/languages/{code}/lists
DELETE /api/languages/{code}/lists/{list_id}
GET /api/languages/{code}/lists/{list_id}/words
POST /api/languages/{code}/lists/{list_id}/words
DELETE /api/languages/{code}/lists/{list_id}/words/{slug}
GET /api/languages
GET /api/ui-languages
GET /api/i18n/{code}
GET /api/library
POST /api/library/shelf
PATCH /api/library/{text_id}
DELETE /api/library/{text_id}
PUT /api/library/{text_id}/position
GET /api/library/{text_id}/position
POST /api/lounge/scores
GET /api/lounge/scores
GET /api/lounge/terminal/{kind}/state
GET /api/lounge/terminal/{kind}/reference
POST /api/lounge/terminal/{kind}/exec
POST /api/lounge/terminal/{kind}/reset
POST /api/migrate/pilot
POST /api/migrate/bundle
GET /api/missions
GET /api/missions/
GET /api/missions/drills
POST /api/missions/drills/{mission_id}/start
POST /api/missions/drills/{mission_id}/complete
GET /api/missions/key-errors
POST /api/missions/repair/start
POST /api/missions/{mission_id}/claim
GET /api/portal
GET /api/portal/
POST /api/portal/creds
POST /api/portal/sync
POST /api/portal/started
POST /api/portal/result
GET /api/orion/asr/status
POST /api/orion/asr
GET /api/orion/config
PUT /api/orion/mode
POST /api/orion/chat
GET /api/orion/messages
POST /api/orion/remember
DELETE /api/orion/messages
GET /api/orion/archive
GET /api/orion/tasks
POST /api/orion/tasks
POST /api/orion/tasks/{tid}/step
POST /api/orion/tasks/{tid}/finish
GET /api/orion/proposals
POST /api/orion/proposals
GET /api/orion/admin/settings
PUT /api/orion/admin/settings
POST /api/orion/admin/role
GET /api/orion/admin/audit
GET /api/orion/agents
PUT /api/orion/auto-switch
PUT /api/orion/agents/{agent_id}/spare
POST /api/orion/agents
PUT /api/orion/agents/{agent_id}
POST /api/orion/agents/{agent_id}/activate
DELETE /api/orion/agents/{agent_id}
GET /api/orion/health
GET /api/languages/{code}/path
GET /api/languages/{code}/path/{level}/{n}
GET /api/languages/{code}/path/{level}/{n}/card
POST /api/languages/{code}/path/{level}/{n}/result
GET /api/pilots/roster
POST /api/pilots/register
POST /api/pilots/login-desktop
POST /api/pilots/login
POST /api/pilots/me/pin
POST /api/pilots/{pilot_id}/clear-pin
PATCH /api/pilots/me
POST /api/pilots/logout
POST /api/pilots/guest
GET /api/pilots/me
DELETE /api/pilots/{pilot_id}
GET /api/pilots/honor
POST /api/pilots/me/avatar
GET /api/pilots/dossier
GET /api/pilots/me/export
GET /api/portal/stats
POST /api/portal/results
PUT /api/portal/mt-user
POST /api/portal/mt-sync
GET /api/quotes/translate
GET /api/quotes/daily
GET /api/radio/nowplaying
GET /api/radio/stations/top
GET /api/radio/stations/search
GET /api/radio/meta/countries
GET /api/radio/meta/languages
GET /api/radio/meta/tags
GET /api/radio/favs
PUT /api/radio/favs
GET /api/reader/word-tr
POST /api/reader/word-tr-batch
GET /api/reader/{text_id}/bilingual
POST /api/reader/translate
GET /api/reader/translate/status
POST /api/sessions
GET /api/sessions
GET /api/sessions/summary
POST /api/sessions/reset
GET /api/slides
POST /api/slides
PUT /api/slides/order
PATCH /api/slides/{slide_id}
DELETE /api/slides/{slide_id}
GET /api/slides/{slide_id}/{kind}
GET /api/slideshow/providers
GET /api/slideshow/images
POST /api/slideshow/unsplash/track
POST /api/speedread/results
GET /api/speedread/results
PATCH /api/teacher/pilots/{pilot_id}
GET /api/teacher/groups
POST /api/teacher/groups
PATCH /api/teacher/groups/{group_id}
DELETE /api/teacher/groups/{group_id}
GET /api/teacher/students
GET /api/teacher/groups/{group_id}/students
POST /api/teacher/groups/{group_id}/members
DELETE /api/teacher/groups/{group_id}/members/{pilot_id}
POST /api/teacher/groups/{group_id}/code
GET /api/teacher/mine
POST /api/teacher/groups/{group_id}/share
POST /api/teacher/join
POST /api/teacher/groups/{group_id}/leave
GET /api/teacher/tasks
GET /api/teacher/coverage
GET /api/teacher/overview
GET /api/terraformer
PUT /api/terraformer/blueprint
PUT /api/terraformer/choice
POST /api/texts
POST /api/texts/pdf/preview
POST /api/texts/pdf/import
POST /api/texts/extract
POST /api/texts/upload
POST /api/texts/bilingual
GET /api/texts/{text_id}
GET /api/texts/{text_id}/content
GET /api/texts/{text_id}/prepared
POST /api/texts/{text_id}/prepared
GET /api/texts/{text_id}/segments
POST /api/texts/glue-fix
POST /api/texts/trim
POST /api/texts/trim-plan
POST /api/texts/prepare-text
GET /api/lounge/trainers/{trainer}/progress
POST /api/lounge/trainers/{trainer}/lessons/{lesson_id}/done
GET /api/lounge/trainers/{trainer}/lessons
GET /api/lounge/trainers/{trainer}/lessons/{lesson_id}
GET /api/lounge/trainers/{trainer}/references
GET /api/tts/voices
GET /api/tts
GET /api/typing-cards/{code}
GET /api/updates/status
POST /api/updates/apply
GET /api/v1/github
POST /api/v1/github/start
POST /api/v1/github/finish
DELETE /api/v1/github
POST /api/localize
POST /api/teacher/groups/{group_id}/assign
PATCH /api/teacher/batches/{batch}
DELETE /api/teacher/batches/{batch}
POST /api/teacher/tasks/{task_id}/review
GET /api/teacher/attention
GET /api/teacher/groups/{group_id}/table
GET /api/teacher/batches/{batch}/report
GET /api/teacher/students/{pilot_id}/report
GET /api/teacher/tasks/{task_id}
POST /api/teacher/students/{pilot_id}/extra
GET /api/teacher/pick
POST /api/teacher/pick
GET /api/teacher/digest
PUT /api/teacher/digest
GET /api/teacher/digest/preview
GET /api/health
GET /api/meta`

func TestWedAPICoverage(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	n := 0
	for _, line := range strings.Split(wedAPIRoutes, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		n++
		method, path, _ := strings.Cut(line, " ")
		sample := path
		switch {
		case strings.Contains(path, "{kind}"), strings.Contains(path, "{trainer}"):
			sample = param.ReplaceAllString(path, "linux")
		case strings.Contains(path, "{code}"):
			sample = param.ReplaceAllString(path, "de")
		case strings.Contains(path, "{category}"):
			sample = param.ReplaceAllString(path, "facts")
		default:
			sample = param.ReplaceAllString(path, "1")
		}
		if !api.Handles(method, sample) {
			t.Errorf("not handled: %s sample=%s", line, sample)
		}
	}
	if n < 300 {
		t.Fatalf("wed route list too short: %d", n)
	}
}
