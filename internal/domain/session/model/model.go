package model

type Session struct {
	Id         int64
	IsAdmin    bool
	Service    bool
	ApiKeyId   string
	ApiKeyName string
}

func NewService() *Session {
	return &Session{Service: true}
}

func (s *Session) IsAuthed() bool {
	return s != nil && !s.Service && s.Id > 0
}

func (s *Session) Admin() bool {
	return s != nil && !s.Service && s.Id > 0 && s.IsAdmin
}

func (s *Session) IsHuman() bool {
	return s.IsAuthed() && s.ApiKeyId == ""
}

func (s *Session) IsService() bool {
	return s != nil && s.Service
}
