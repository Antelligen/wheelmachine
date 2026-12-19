package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// A caller that passes the API's answers on as they are - wm-mcp's tools of CI and CD, which answer as Wheelmachine's hosted
// MCP server answers, with every field the API sent in the API's own order - has each call's answer kept as it was sent,
// beside the value it is read into, so that no field a type of this package does not name yet is lost on the way.

type answerKey struct{}

// KeepAnswer is a context whose calls keep the JSON the API answered them with, as it was sent, in *raw: the last call's.
func KeepAnswer(ctx context.Context, raw *json.RawMessage) context.Context {
	return context.WithValue(ctx, answerKey{}, raw)
}

// keptAnswer is where a call made with ctx keeps its answer: nil where it keeps none.
func keptAnswer(ctx context.Context) *json.RawMessage {
	raw, _ := ctx.Value(answerKey{}).(*json.RawMessage)
	return raw
}

// readAnswerKept is readAnswer, the answer's JSON kept in *keep as well.
func readAnswerKept(res *http.Response, out any, keep *json.RawMessage) error {
	*keep = nil
	if out == nil || res.StatusCode == http.StatusNoContent {
		return readAnswer(res, out)
	}
	raw, err := io.ReadAll(res.Body)
	if err == nil {
		err = json.Unmarshal(raw, out)
	}
	if err != nil {
		return fmt.Errorf("the API's answer could not be read (request %s): %w", res.Header.Get("X-Request-Id"), err)
	}
	*keep = raw
	if b, ok := out.(interface{ fromBefore() }); ok {
		b.fromBefore()
	}
	return nil
}
