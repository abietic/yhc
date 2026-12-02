// Package processtree owns helper process groups and Windows jobs.
package processtree

type Tree interface {
	Terminate() error
	Kill() error
	Close() error
}
