package manager

type sessionStore interface {
	load(origin string) (string, error)
	save(origin, token string) error
	remove(origin string) error
}
