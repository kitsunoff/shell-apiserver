package shell

import (
	"encoding/json"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
)

// shellWatch implements watch.Interface backed by a shell script.
type shellWatch struct {
	gvk     schema.GroupVersionKind
	lines   <-chan []byte
	errs    <-chan error
	results chan watch.Event
	done    chan struct{}
}

// watchEvent represents the JSON format of watch events from watch.sh.
type watchEvent struct {
	Type   string                 `json:"type"`
	Object map[string]interface{} `json:"object"`
}

func newShellWatch(gvk schema.GroupVersionKind, lines <-chan []byte, errs <-chan error) *shellWatch {
	w := &shellWatch{
		gvk:     gvk,
		lines:   lines,
		errs:    errs,
		results: make(chan watch.Event, 100),
		done:    make(chan struct{}),
	}

	go w.run()

	return w
}

func (w *shellWatch) run() {
	defer close(w.results)

	for {
		select {
		case <-w.done:
			return
		case line, ok := <-w.lines:
			if !ok {
				return
			}

			event, err := w.parseLine(line)
			if err != nil {
				w.results <- watch.Event{
					Type: watch.Error,
					Object: &unstructured.Unstructured{
						Object: map[string]interface{}{
							"error": err.Error(),
						},
					},
				}
				continue
			}

			w.results <- *event

		case err, ok := <-w.errs:
			if ok && err != nil {
				w.results <- watch.Event{
					Type: watch.Error,
					Object: &unstructured.Unstructured{
						Object: map[string]interface{}{
							"error": err.Error(),
						},
					},
				}
			}
		}
	}
}

func (w *shellWatch) parseLine(line []byte) (*watch.Event, error) {
	var evt watchEvent
	if err := json.Unmarshal(line, &evt); err != nil {
		return nil, err
	}

	eventType := watch.EventType(evt.Type)

	obj := &unstructured.Unstructured{Object: evt.Object}
	obj.SetGroupVersionKind(w.gvk)

	return &watch.Event{
		Type:   eventType,
		Object: obj,
	}, nil
}

// Stop stops watching.
func (w *shellWatch) Stop() {
	select {
	case <-w.done:
	default:
		close(w.done)
	}
}

// ResultChan returns a channel of watch events.
func (w *shellWatch) ResultChan() <-chan watch.Event {
	return w.results
}
