// Command promo-tribute drains the tribute queue: for every picture waiting in
// promo-api it renders four restyled variants per feed on ComfyUI and leaves a
// draft for each feed behind. Every feed gets its own styles, so a follower of
// both accounts never sees the same post twice. It runs on the Spark before midnight, while ComfyUI still has the
// GPU; the draft it makes is approved by a human in Telegram like any other.
//
// Environment: PROMO_API_URL, PROMO_TOKEN, optional COMFY_URL.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/lioilsources/promoclown/internal/client"
	"github.com/lioilsources/promoclown/internal/core"
	"github.com/lioilsources/promoclown/internal/model"
	"github.com/lioilsources/promoclown/internal/restyle"
)

const usage = `usage: promo-tribute run [--variants 4] [--max 0] [--template "..."] [--dry-run]
                         [--hot 93] [--cool 87] [--max-wait 10m] [--thermal-csv PATH]
                         [--retry-failed 3]

Renders every queued tribute and drafts the post. Nothing is published.

  --variants N   images per post (default 4, the most X and Bluesky take).
                 Every feed the project posts to (X, plus Bluesky when it has
                 a channel) gets its own N styles, none shared with another
                 feed and no painter twice: two feeds render 2×N images
  --max N        stop after N tributes (default 0, the whole queue)
  --template T   post text; {credit} is the author's handle, {styles} the
                 style labels, {by} the bot's name (default TsumikiBot),
                 {link} the project's website (left out by default: the link
                 belongs in the account profile)
  --by NAME      signature under the post (default TsumikiBot)
  --seed N       repeat a run's style choice and generation seeds
  --dry-run      list the queued tributes and the styles each would get;
                 read-only: nothing is claimed, rendered or marked failed,
                 the queue is left exactly as it was
  --hot C        before each tribute and each image, pause when the Spark's
                 hottest thermal zone is at or above C (default 93)
  --cool C       and stay paused until it is below C (default 87)
  --max-wait D   longest single pause (default 10m); after it the run ends
                 and what is still queued waits for the next one
  --retry-failed N  at the start of a run, put failed tributes back in the
                 queue until each has failed N times (default 3; 0 = never).
                 A tribute cut off by the run's time limit is lost otherwise.
  --thermal-csv  the thermal log whose last row is read (default
                 ~/ops/thermal.csv). A missing or stale log pauses too; an
                 empty path turns the guard off. A run with tributes to
                 render notes its start and end in thermal-events.csv beside it.

Env: PROMO_API_URL, PROMO_TOKEN, COMFY_URL (default http://127.0.0.1:8188),
     PROMO_THERMAL_CSV
`

// The credit stays first — the post exists to point at the artist — with the
// bot's name as a signature underneath, so a viewer who likes the picture
// knows what made it before they check the account's profile. The link
// itself lives in the profile, not in every post — X charges $0.20 for a
// post carrying a link against $0.015 for one without, and three tributes a
// day is the difference between $18 and $1.40 a month. {link} is still
// available for a project that wants it in the text instead of {by}.
const defaultTemplate = "Tribute to {credit} 🎨\n\n{styles}\n\nby {by}"

// defaultBy is the signature {by} expands to when the project does not name
// one of its own.
const defaultBy = "TsumikiBot"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "run" {
		fmt.Fprint(stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet("promo-tribute run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	variants := fs.Int("variants", 4, "")
	max := fs.Int("max", 0, "")
	template := fs.String("template", defaultTemplate, "")
	by := fs.String("by", defaultBy, "")
	seed := fs.Uint64("seed", 0, "")
	comfyURL := fs.String("comfy", envOr("COMFY_URL", "http://127.0.0.1:8188"), "")
	dryRun := fs.Bool("dry-run", false, "")
	hot := fs.Float64("hot", defaultHotC, "")
	cool := fs.Float64("cool", defaultCoolC, "")
	maxWait := fs.Duration("max-wait", defaultMaxWait, "")
	thermalCSV := fs.String("thermal-csv", defaultThermalCSV(), "")
	retryFailed := fs.Int("retry-failed", 3, "")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *cool > *hot {
		fmt.Fprintln(stderr, "promo-tribute: --cool must not be above --hot")
		return 2
	}
	if *variants < 1 || *variants > 4 {
		fmt.Fprintln(stderr, "promo-tribute: --variants must be between 1 and 4")
		return 2
	}

	token := os.Getenv("PROMO_TOKEN")
	if token == "" {
		fmt.Fprintln(stderr, "promo-tribute: PROMO_TOKEN is not set")
		return 2
	}
	apiURL := os.Getenv("PROMO_API_URL")
	if apiURL == "" {
		fmt.Fprintln(stderr, "promo-tribute: PROMO_API_URL is not set (see deploy/spark/promo.env.example)")
		return 2
	}
	api := client.New(apiURL, token)

	w := &worker{
		api:      api,
		comfy:    restyle.New(*comfyURL),
		variants: *variants,
		template: *template,
		by:       *by,
		thermal:  newThermalGuard(*thermalCSV, *hot, *cool, *maxWait, stderr),
		out:      stdout,
		errOut:   stderr,
	}
	w.comfy.Before = w.thermal.wait
	if *seed != 0 {
		w.comfy.Rand = restyle.NewRand(*seed)
		w.rand = restyle.NewRand(*seed)
	}
	w.comfy.Progress = func(i, total int, s restyle.Style, done bool) {
		state := "rendering"
		if done {
			state = "done"
		}
		fmt.Fprintf(stderr, "  [%d/%d] %s %s\n", i+1, total, s.Label, state)
	}

	if *dryRun {
		n, err := w.preview(ctx, *max)
		if err != nil {
			fmt.Fprintf(stderr, "promo-tribute: %v\n", err)
			return 1
		}
		fmt.Fprintf(stderr, "tributes previewed: %d (dry run, queue untouched)\n", n)
		return 0
	}

	if *retryFailed > 0 {
		back, err := api.RequeueFailedTributes(ctx, *retryFailed)
		if err != nil {
			fmt.Fprintf(stderr, "promo-tribute: requeue failed tributes: %v\n", err)
		}
		for _, t := range back {
			fmt.Fprintf(stderr, "tribute #%d back in the queue (failed %d× so far)\n", t.ID, t.Attempts)
		}
	}

	// The count is only for the events log, so the queue is listed only when
	// there is one to write to; the claim loop is what drains.
	var queued []model.Tribute
	if w.thermal.on() {
		var err error
		if queued, err = api.Tributes(ctx, "queued", previewListLimit); err != nil {
			fmt.Fprintf(stderr, "promo-tribute: list queued tributes: %v\n", err)
		}
	}
	if len(queued) > 0 {
		w.thermal.event(fmt.Sprintf("start (%d tributů)", len(queued)))
	}
	done, failed := w.drain(ctx, *max)
	fmt.Fprintf(stderr, "tributes drafted: %d, failed: %d\n", done, failed)
	if len(queued) > 0 {
		note := fmt.Sprintf("konec (%d hotovo, %d chyb)", done, failed)
		if w.overheated {
			note = fmt.Sprintf("konec (%d hotovo, %d chyb, zastaveno teplotou)", done, failed)
		}
		w.thermal.event(note)
	}
	if failed > 0 || w.overheated {
		return 1
	}
	return 0
}

type worker struct {
	api      *client.Client
	comfy    *restyle.Client
	variants int
	template string
	by       string
	thermal  *thermalGuard
	// overheated is set when a thermal wait ran out and ended the run early.
	overheated bool
	rand       *rand.Rand
	out        io.Writer
	errOut     io.Writer
}

// previewListLimit is the most tributes a dry run looks at; promo-api caps a
// list at this many anyway.
const previewListLimit = 500

// preview is the dry run. It reads the queue through the list endpoint and
// never claims or finishes anything: claiming flips a row to "running", and a
// row given back with an error lands in "failed", which the agent token cannot
// undo (retry is admin-only). On 2026-09-30 that turned tributes #34–#36 into
// failures.
func (w *worker) preview(ctx context.Context, max int) (int, error) {
	queued, err := w.api.Tributes(ctx, "queued", previewListLimit)
	if err != nil {
		return 0, fmt.Errorf("list queued tributes: %w", err)
	}
	// The list is newest first; a real run claims the oldest first.
	slices.SortFunc(queued, func(a, b model.Tribute) int { return cmp.Compare(a.ID, b.ID) })
	if max > 0 && len(queued) > max {
		queued = queued[:max]
	}
	projects := map[string]model.Project{}
	for _, t := range queued {
		p, ok := projects[t.Project]
		if !ok {
			// Read-only like the rest of the dry run. A project that cannot
			// be read is previewed with X alone, which every tribute gets.
			if p, err = w.api.Project(ctx, t.Project); err != nil {
				fmt.Fprintf(w.errOut, "  project %q: %v; previewing X only\n", t.Project, err)
			}
			projects[t.Project] = p
		}
		parts := []string{}
		for _, fs := range pickFeedStyles(feedsFor(p), w.variants, w.rand) {
			ids := make([]string, len(fs.styles))
			for i, s := range fs.styles {
				ids[i] = s.ID
			}
			parts = append(parts, fs.feed.platform+": "+strings.Join(ids, ", "))
		}
		fmt.Fprintf(w.out, "#%d %s → %s\n", t.ID, t.Credit, strings.Join(parts, " | "))
	}
	return len(queued), nil
}

func (w *worker) drain(ctx context.Context, max int) (done, failed int) {
	for max == 0 || done+failed < max {
		// Cool down before claiming: a tribute claimed and then abandoned to a
		// wait that outlasts the run would be recorded as failed.
		if ctx.Err() != nil {
			return done, failed
		}
		if err := w.thermal.wait(ctx); err != nil {
			if errors.Is(err, errThermalWait) {
				w.overheated = true
				fmt.Fprintf(w.errOut, "stopping: %v; the queue keeps the rest\n", err)
			}
			return done, failed
		}
		t, err := w.api.ClaimTribute(ctx)
		if client.IsNotFound(err) {
			return done, failed
		}
		if err != nil {
			fmt.Fprintf(w.errOut, "claim failed: %v\n", err)
			return done, failed + 1
		}
		fmt.Fprintf(w.errOut, "tribute #%d: %s by %s\n", t.ID, t.SourcePath, t.Credit)
		if err := w.process(ctx, t); err != nil {
			failed++
			fmt.Fprintf(w.errOut, "tribute #%d failed: %v\n", t.ID, err)
			// The queue must not keep a row "running" after the process that
			// claimed it has given up on it.
			if _, ferr := w.api.FinishTribute(context.WithoutCancel(ctx), t.ID,
				model.TributeDoneRequest{Error: err.Error(), Final: finalFailure(err)}); ferr != nil {
				fmt.Fprintf(w.errOut, "tribute #%d: could not record the failure: %v\n", t.ID, ferr)
			}
			if errors.Is(err, errThermalWait) {
				w.overheated = true
				fmt.Fprintln(w.errOut, "stopping: the box did not cool down; the queue keeps the rest")
				return done, failed
			}
			continue
		}
		done++
	}
	return done, failed
}

func (w *worker) process(ctx context.Context, t model.Tribute) error {
	project, err := w.api.Project(ctx, t.Project)
	if err != nil {
		return err
	}
	picks := pickFeedStyles(feedsFor(project), w.variants, w.rand)
	if len(picks) == 0 {
		return errors.New("the style catalog is empty")
	}
	var all []restyle.Style
	for _, fs := range picks {
		all = append(all, fs.styles...)
	}

	dir, err := os.MkdirTemp("", "promo-tribute-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	src := filepath.Join(dir, "source"+filepath.Ext(t.SourcePath))
	if err := w.api.DownloadAsset(ctx, t.SourcePath, src); err != nil {
		return fmt.Errorf("fetch %s: %w", t.SourcePath, err)
	}

	// One batch for every feed: the source is uploaded to ComfyUI once and the
	// results come back in the order of all, feed after feed.
	results, err := w.comfy.Restyle(ctx, src, all, filepath.Join(dir, "out"))
	if err != nil {
		return err
	}
	media := make([]string, 0, len(results))
	for _, r := range results {
		asset, err := w.api.UploadAsset(ctx, t.Project, r.Path)
		if err != nil {
			return fmt.Errorf("upload %s: %w", filepath.Base(r.Path), err)
		}
		media = append(media, asset.Path)
	}

	// The first feed is X: its draft is the one the queue records, and failing
	// it fails the tribute. Any other feed's draft is approved on its own, and
	// failing it does not undo the X draft.
	var primary *model.PostResult
	var ids []string
	offset := 0
	for i, fs := range picks {
		labels := make([]string, len(fs.styles))
		feedIDs := make([]string, len(fs.styles))
		for j, s := range fs.styles {
			labels[j], feedIDs[j] = s.Label, s.ID
		}
		feedMedia := media[offset : offset+len(fs.styles)]
		offset += len(fs.styles)
		draft, err := w.api.Draft(ctx, model.DraftRequest{
			Project:    t.Project,
			Platform:   fs.feed.platform,
			Text:       fs.feed.text(w.template, t, project, labels, w.by),
			MediaPaths: feedMedia,
		})
		if err != nil {
			if i == 0 {
				return err
			}
			fmt.Fprintf(w.errOut, "  %s draft for tribute #%d failed: %v\n", fs.feed.platform, t.ID, err)
			continue
		}
		ids = append(ids, feedIDs...)
		if i == 0 {
			primary = &draft
			continue
		}
		fmt.Fprintf(w.out, "#%d → %s draft #%d (%s)\n", t.ID, fs.feed.platform, draft.Post.ID, strings.Join(feedIDs, ", "))
	}
	if _, err := w.api.FinishTribute(ctx, t.ID, model.TributeDoneRequest{
		PostID: primary.Post.ID, Styles: ids,
	}); err != nil {
		return fmt.Errorf("draft #%d made, but the queue still says running: %w", primary.Post.ID, err)
	}
	fmt.Fprintf(w.out, "#%d → draft #%d (%s)\n", t.ID, primary.Post.ID, strings.Join(ids[:len(picks[0].styles)], ", "))
	for _, warn := range primary.Warnings {
		fmt.Fprintf(w.errOut, "  warning: %s\n", warn)
	}
	return nil
}

// feed is one place a tribute is posted to and how its text is written there.
type feed struct {
	platform string
	text     func(template string, t model.Tribute, p model.Project, labels []string, by string) string
}

// tributeFeeds lists every feed a tribute can go to, X first: X is drafted for
// every project, the rest only for a project with its own channel there. A new
// feed is a row here plus a text builder that fits its length limit.
var tributeFeeds = []feed{
	{model.PlatformX, postText},
	{model.PlatformBluesky, blueskyPostText},
}

// feedsFor is the feeds this project's tributes go to.
func feedsFor(p model.Project) []feed {
	out := []feed{tributeFeeds[0]}
	for _, f := range tributeFeeds[1:] {
		if p.Account(f.platform) != "" {
			out = append(out, f)
		}
	}
	return out
}

type feedStyles struct {
	feed   feed
	styles []restyle.Style
}

// pickFeedStyles gives every feed n styles of its own. They are picked in one
// draw, so no style and no painter repeats across feeds. A feed the catalog
// runs out for is left out; X always comes first.
func pickFeedStyles(feeds []feed, n int, rnd *rand.Rand) []feedStyles {
	styles := restyle.Pick(n*len(feeds), rnd)
	out := make([]feedStyles, 0, len(feeds))
	for _, f := range feeds {
		if len(styles) == 0 {
			break
		}
		k := min(n, len(styles))
		out = append(out, feedStyles{feed: f, styles: styles[:k]})
		styles = styles[k:]
	}
	return out
}

// postText fills the template and, if the result does not fit X, drops the
// style list — the credit and the link are the parts that have to survive.
func postText(template string, t model.Tribute, p model.Project, labels []string, by string) string {
	return buildText(template, t, p, labels, by, func(s string) bool { return core.XLength(s) <= 280 })
}

// blueskyPostText is the Bluesky variant: the credit is an X handle, which
// means nothing on Bluesky, so it names the author and links their X profile.
func blueskyPostText(template string, t model.Tribute, p model.Project, labels []string, by string) string {
	t.Credit = blueskyCredit(t.Credit)
	return buildText(template, t, p, labels, by, func(s string) bool { return core.GraphemeLength(s) <= 300 })
}

// blueskyCredit turns "@handle" into "handle (x.com/handle)"; anything that is
// not a bare X handle is kept as it is.
func blueskyCredit(credit string) string {
	h := strings.TrimPrefix(strings.TrimSpace(credit), "@")
	if h == "" || h == strings.TrimSpace(credit) || strings.ContainsAny(h, " /.@") {
		return credit
	}
	return h + " (x.com/" + h + ")"
}

func buildText(template string, t model.Tribute, p model.Project, labels []string, by string, fits func(string) bool) string {
	link := p.WebsiteURL
	if link == "" && len(p.Links()) > 0 {
		link = p.Links()[0]
	}
	fill := func(styles string) string {
		out := strings.NewReplacer(
			"{credit}", t.Credit,
			"{link}", link,
			"{by}", by,
			"{styles}", styles,
			"{note}", t.Note,
		).Replace(template)
		return strings.TrimSpace(collapseBlankLines(out))
	}
	text := fill(strings.Join(labels, " · "))
	if !fits(text) {
		text = fill("")
	}
	return text
}

// collapseBlankLines tidies up after an empty placeholder.
func collapseBlankLines(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return s
}

// finalFailure reports errors that rendering the same picture again cannot
// fix: the face models found no face in it (tributes #39, #48, #58, #89, #90).
func finalFailure(err error) bool {
	return strings.Contains(err.Error(), "No face detected")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
