// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package kind

import (
	"time"

	"github.com/code2rich/rigdepot/ext/resource"
)

// Mapper is implemented by a Spec that describes a part of a team's environments: an
// environment, a server or a database. Such a resource is not delivered on its own (its kind has
// no forms); the core collects the entries of every one a person gets and renders them into one
// environment map for the AI.
//
// An entry describes; it never holds a password, a key or a token. Where a file refers to a
// secret, the entry has at most the account's user name, and the secret's name is only
// available through SecretUser.
type Mapper interface {
	// MapEntry returns the resource's entry. Exactly one of its Env, Server and Database is
	// set, the one that matches the resource's kind.
	MapEntry() MapEntry
}

// MapEntry is one resource of the environment map.
type MapEntry struct {
	// Kind is resource.KindEnv, resource.KindServer or resource.KindDatabase, and says which
	// one of Env, Server and Database is set.
	Kind string
	// Code is the resource's code.
	Code string
	// Name and Summary are the resource's display name and one-line summary, from its meta.
	Name    string
	Summary string

	Env      *EnvEntry
	Server   *ServerEntry
	Database *DatabaseEntry
}

// EnvEntry is an environment: envs/<code>.yaml.
type EnvEntry struct {
	// Tier is the environment's tier, always one of the four.
	Tier resource.Tier
	// URLs are its entry points, for people and the AI: the admin console, the API docs.
	URLs []MapLink
	// Accounts are the shared test accounts registered for it, by name and user name.
	Accounts []MapAccount
	// Depends are what it depends on: other environments of the repository, or things outside.
	Depends []EnvDepend
	// Rules are what the AI is told to keep to there, in the repository's words. They are text,
	// not a gate.
	Rules []string
}

// MapLink is a named address.
type MapLink struct {
	Name string
	URL  string
}

// MapAccount is a shared account of an environment. Its password stays a secret reference and
// is not part of the entry.
type MapAccount struct {
	// Name says what the account is for, such as "operations admin".
	Name string
	// User is the user name to sign in with.
	User string
}

// EnvDepend is one thing an environment depends on: either another environment of the
// repository (Env), or something outside it (Name and URL).
type EnvDepend struct {
	// Env is the code of the environment depended on; empty for something outside.
	Env  string
	Name string
	URL  string
	// Note says what the dependency is for.
	Note string
}

// ServerEntry is a server: servers/<code>.yaml.
type ServerEntry struct {
	// Env is the code of the environment it belongs to. Its tier is that environment's.
	Env string
	// Host is the host name or address.
	Host string
	// OS is "linux", "windows" or "macos".
	OS string
	// Role says what runs there, in the repository's words.
	Role string
	// Via is the code of the server it is reached through, such as a bastion; empty for none.
	Via string
	// Login is how a person signs in. Its key or password stays a secret reference and is not
	// part of the entry.
	Login ServerLogin
	// Paths are the directories worth looking at, such as where the logs are.
	Paths []MapPath
	// Access is what the AI may do there through Rigdepot.
	Access ServerAccess
}

// The values of ServerLogin.Method.
const (
	LoginSSHKey   = "ssh-key"
	LoginSSHCert  = "ssh-cert"
	LoginPassword = "password"
	LoginNone     = "none"
)

// ServerLogin is how to sign in to a server.
type ServerLogin struct {
	// Method is LoginSSHKey, LoginSSHCert, LoginPassword or LoginNone.
	Method string
	User   string
}

// MapPath is a directory and what is in it.
type MapPath struct {
	Path string
	Note string
}

// ServerAccess is the AI's access level for a server.
type ServerAccess struct {
	// Level is LevelNone, LevelRead or LevelExec. Empty when the file does not say; the level
	// is then DefaultLevel of the environment's tier.
	Level Level
	// Allow narrows the commands of the read level to these. Empty means the default list.
	Allow []string
}

// The values of DatabaseEntry.Engine. Only EnginePostgres and EngineMySQL can be given a level
// other than LevelNone: their statements can be classified.
const (
	EnginePostgres = "postgres"
	EngineMySQL    = "mysql"
	EngineSQLite   = "sqlite"
	EngineRedis    = "redis"
	EngineMongoDB  = "mongodb"
	EngineOther    = "other"
)

// DatabaseEntry is a database: databases/<code>.yaml.
type DatabaseEntry struct {
	// Env is the code of the environment it belongs to. Its tier is that environment's.
	Env string
	// Engine is one of the Engine constants.
	Engine  string
	Version string
	Host    string
	// Port is zero when the file does not say.
	Port int
	// Database is the name of the database on the server.
	Database string
	// Via is the code of the server it is reached through; empty for none.
	Via string
	// Read is the read-only account the AI uses, nil when there is none.
	Read *DatabaseAccount
	// Write is the read-write account, nil when there is none.
	Write *DatabaseAccount
	// Notes describe the tables, in the repository's words.
	Notes []string
	// Access is what the AI may do there through Rigdepot.
	Access DatabaseAccess
}

// DatabaseAccount is an account of a database. Its password stays a secret reference and is not
// part of the entry.
type DatabaseAccount struct {
	User string
	// NoAI is true when the file says ai: false: the account is listed for people, and the AI
	// never uses it.
	NoAI bool
}

// DatabaseAccess is the AI's access level for a database.
type DatabaseAccess struct {
	// Level is LevelNone, LevelRead or LevelWrite. Empty when the file does not say; the level
	// is then DefaultLevel of the environment's tier.
	Level Level
	// MaxRows is the most rows one query returns; zero when the file does not say.
	MaxRows int
	// Timeout is how long one query may take; zero when the file does not say.
	Timeout time.Duration
}

// Level is what the AI may do with a server or a database through Rigdepot. A database takes
// LevelNone, LevelRead or LevelWrite; a server LevelNone, LevelRead or LevelExec. The level is
// not the account's permission: the hardest limit is always the account itself, so the read
// level goes with a read-only account.
type Level string

const (
	// LevelNone: the AI knows the resource is there and does not connect to it.
	LevelNone Level = "none"
	// LevelRead: queries that read, or the read-only commands of a server.
	LevelRead Level = "read"
	// LevelWrite: statements that change data, each confirmed by the person (databases only).
	LevelWrite Level = "write"
	// LevelExec: commands beyond the read-only list, each confirmed by the person (servers
	// only).
	LevelExec Level = "exec"
)

// DefaultLevel returns the level of a server or database whose file does not set one, by the
// tier of its environment: LevelRead for dev and test, LevelNone for staging, production, and
// anything that is not one of the four tiers.
func DefaultLevel(t resource.Tier) Level {
	if t == resource.TierDev || t == resource.TierTest {
		return LevelRead
	}
	return LevelNone
}
