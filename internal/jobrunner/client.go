package jobrunner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// The twin's own ways for a runner (docs/actions-runner.md#what-it-asks-of-the-twin): the
// control plane, where GitHub has a protocol of its own.

// ErrTwin is an answer of the twin's control plane that isn't the one hoped for.
var ErrTwin = errors.New("the twin")

type twin struct {
	base string
	http *http.Client
}

// ask sends a request to the control plane, and decodes a 2xx into out. Any other status is
// answered with its body, and no error.
func (t twin) ask(ctx context.Context, method, path string, body []byte, out any) (status int, said string, err error) {
	req, err := http.NewRequestWithContext(ctx, method, t.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, "", fmt.Errorf("%w: %s %s: %w", ErrTwin, method, path, err)
	}
	res, err := t.http.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("%w: %s %s: %w", ErrTwin, method, path, err)
	}
	defer res.Body.Close() //nolint:errcheck // read to its end below
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, "", fmt.Errorf("%w: %s %s: %w", ErrTwin, method, path, err)
	}
	if res.StatusCode/100 == 2 && out != nil {
		if err := json.Unmarshal(answer, out); err != nil {
			return 0, "", fmt.Errorf("%w: %s %s: %w: %s", ErrTwin, method, path, err, answer)
		}
	}
	return res.StatusCode, string(answer), nil
}

// must is ask for an answer that has to be a 2xx.
func (t twin) must(ctx context.Context, method, path string, body []byte, out any) error {
	status, said, err := t.ask(ctx, method, path, body, out)
	if err == nil && status/100 != 2 {
		err = fmt.Errorf("%w: %s %s: %d %s", ErrTwin, method, path, status, said)
	}
	return err
}

// seq is the sequence number of the log's last event.
func (t twin) seq(ctx context.Context) (int64, error) {
	var status struct {
		Seq int64 `json:"seq"`
	}
	err := t.must(ctx, http.MethodGet, "/_twin/status", nil, &status)
	return status.Seq, err
}

// waiting are the jobs that no runner has, in the twin's order.
func (t twin) waiting(ctx context.Context) ([]int64, error) {
	var page struct {
		Jobs []struct {
			Job   string `json:"job"`
			State string `json:"state"`
		} `json:"jobs"`
	}
	if err := t.must(ctx, http.MethodGet, "/_twin/runners", nil, &page); err != nil {
		return nil, err
	}
	var out []int64
	for _, j := range page.Jobs {
		if id, err := strconv.ParseInt(j.Job, 10, 64); err == nil && j.State == "waiting" {
			out = append(out, id)
		}
	}
	return out, nil
}

// handed is a job as the twin hands it (GET /_twin/actions/job).
type handed struct {
	Job            int64    `json:"job"`
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Status         string   `json:"status"`
	Stopping       bool     `json:"stopping"`
	Repository     string   `json:"repository"`
	Labels         []string `json:"labels"`
	TimeoutMinutes int      `json:"timeout_minutes"`
	Run            struct {
		ID      int64 `json:"id"`
		Number  int   `json:"number"`
		Attempt int   `json:"attempt"`
	} `json:"run"`
	Workflow struct {
		Path string `json:"path"`
		SHA  string `json:"sha"`
		Text string `json:"text"`
	} `json:"workflow"`
	Contexts map[string]json.RawMessage `json:"contexts"`
	Unknown  []string                   `json:"unknown"`
}

// job asks for a job; ok is false for one that the twin doesn't hand, with why.
func (t twin) job(ctx context.Context, id int64) (h handed, ok bool, why string, err error) {
	status, said, err := t.ask(ctx, http.MethodGet, "/_twin/actions/job?job="+strconv.FormatInt(id, 10), nil, &h)
	return h, status == http.StatusOK, said, err
}

type jobToken struct {
	Token       string            `json:"token"`
	Permissions map[string]string `json:"permissions"`
}

func (t twin) token(ctx context.Context, job int64) (jobToken, error) {
	var out jobToken
	err := t.must(ctx, http.MethodPost, "/_twin/actions/token", fmt.Appendf(nil, `{"job":%d}`, job), &out)
	return out, err
}

// reportedStep is a step in a job's report (check_run_updated).
type reportedStep struct {
	Name       string `json:"name"`
	Number     int    `json:"number"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	Log        any    `json:"log,omitempty"`
}

type reportedRunner struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	GroupID   int    `json:"group_id"`
	GroupName string `json:"group_name"`
}

// report is what a runner says of a job.
type report struct {
	Repo       string            `json:"repo"`
	Run        int64             `json:"run"`
	Status     string            `json:"status,omitempty"`
	Conclusion string            `json:"conclusion,omitempty"`
	Runner     *reportedRunner   `json:"runner,omitempty"`
	Steps      []reportedStep    `json:"steps,omitempty"`
	Outputs    map[string]string `json:"outputs,omitempty"`
	// EnvironmentURL is what the url of the job's environment came to, where the file's is
	// an expression, which only the steps' outputs can settle.
	EnvironmentURL *string `json:"environment_url,omitempty"`
}

// tell reports on a job, as GitHub Actions' bot; ok is false if the twin refuses it, with
// its words.
func (t twin) tell(ctx context.Context, r report) (ok bool, said string, err error) {
	line, err := json.Marshal(map[string]any{"actor": "github-actions[bot]", "type": "check_run_updated", "payload": r})
	if err != nil {
		return false, "", fmt.Errorf("%w: a report: %w", ErrTwin, err)
	}
	status, said, err := t.ask(ctx, http.MethodPost, "/_twin/events", line, nil)
	return status/100 == 2, said, err
}

// inlineMax is the longest log that a report may have in it (docs/actions.md#logs).
const inlineMax = 64 << 10

// logOf is a step's log as a report has it: the text, or a blob put in the twin's store
// for one that is too long. Without a store its end is kept, and it says so.
func (t twin) logOf(ctx context.Context, text string) any {
	if len(text) <= inlineMax {
		return text
	}
	sum := sha256.Sum256([]byte(text))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if status, _, err := t.ask(ctx, http.MethodPut, "/_twin/blobs/"+digest, []byte(text), nil); err == nil && status/100 == 2 {
		return map[string]any{"digest": digest, "size": len(text)}
	}
	const note = "##[warning]The log was cut to its end: the twin has no blob store for one over 64 KiB (-blob-dir).\n"
	return note + text[len(text)-inlineMax+len(note):]
}

// until waits for an event of one of the types after a sequence number, for some seconds at
// most, and says whether one came.
func (t twin) until(ctx context.Context, after int64, seconds int, types ...string) bool {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	came := make(chan bool, len(types))
	for _, typ := range types {
		go func() {
			body := fmt.Appendf(nil, `{"until":{"type":%q,"after":%d},"timeout":%d}`, typ, after, seconds)
			status, _, err := t.ask(ctx, http.MethodPost, "/_twin/webhooks/wait", body, nil)
			came <- err == nil && status == http.StatusOK
		}()
	}
	for range types {
		if <-came {
			return true
		}
	}
	return false
}
