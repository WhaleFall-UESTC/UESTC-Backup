package manager

type windowsSessionStore struct{}

func systemSessionStore() sessionStore { return windowsSessionStore{} }

const accountNamespace = "UESTC-Backup/session/"

func (windowsSessionStore) load(origin string) (string, error) {
	return (windowsScheduleCredentials{}).read(accountNamespace + origin)
}

func (windowsSessionStore) save(origin, token string) error {
	return (windowsScheduleCredentials{}).write(accountNamespace+origin, token)
}

func (windowsSessionStore) remove(origin string) error {
	return (windowsScheduleCredentials{}).remove(accountNamespace + origin)
}
