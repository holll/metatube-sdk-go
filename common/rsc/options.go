package rsc

// Option configures FindObject.
type Option func(*options)

type options struct {
	keys    []string
	filters []func(map[string]any) bool
}

// RequireKeys only matches objects that have all the keys, case-sensitively.
func RequireKeys(keys ...string) Option {
	return func(o *options) { o.keys = append(o.keys, keys...) }
}

// RequireString only matches objects whose string at key satisfies match.
func RequireString(key string, match func(string) bool) Option {
	return func(o *options) {
		o.filters = append(o.filters, func(obj map[string]any) bool {
			s, ok := obj[key].(string)
			return ok && match(s)
		})
	}
}

func (o options) matches(obj map[string]any) bool {
	if !hasKeys(obj, o.keys) {
		return false
	}
	for _, match := range o.filters {
		if !match(obj) {
			return false
		}
	}
	return true
}
