// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

// Package catalog manages resources, drafts, versions, publish, rollback and retire, references
// and impact, and source imports.
//
// # Content comes in as drafts
//
// Content reaches the catalog three ways, and all three end in the same place: an import from
// a resource repository (ImportRepo, run by the source's pull job), an archive uploaded on the
// web or with rgd (Upload), and a one-document resource registered on the web (PutDefinition).
// An upload and a registration are written out as a repository of one resource and read by
// the same reader (internal/repoformat on bundle.ReadTree), so the path safety rules, the
// schemas and the checks are exactly an import's. Every resource is checked like rgd check
// does (internal/check: FromRepo, Refused, FindingIDs; the reader's notices as advisory
// findings), with the same rule set, and the result is stored with the draft.
//
// A draft never reaches anyone's computer. Publishing is a separate, explicit request by a
// person (Publish) with the draft's ETag (its content digest) in If-Match, so nobody publishes
// content they have not seen; a must-fix finding that is not waived refuses it. Publishing is
// one transaction: the audit entry, a new version, the live pointer and the settings from the
// draft's metadata, the draft cleared.
//
// # Versions are never changed
//
// resource_versions is insert-only, and the database refuses UPDATE and DELETE on it (migration
// 0013). A rollback (Rollback) publishes an earlier version's content again as a new version
// that names it in RollbackOf. Bundles are stored once per address in blobs: the deterministic
// tar of bundle.Pack, addressed by the SHA-256 of its bytes.
//
// # Imports are idempotent and never delete
//
// Importing the same commit again changes nothing: content equal to the draft's is skipped,
// and content equal to the live version's leaves no draft. A resource the reader refuses keeps
// whatever the catalog had for it, and one that left the repository is not touched: a failed
// or partial read is unknown, not a deletion. Each resource is saved in its own transaction.
//
// # Sources
//
// A source is a Git repository the catalog imports from (CreateSource, UpdateSource,
// OrderSources, DeleteSource; platform administrators only). The background job source-sync
// (PullSources, every SourcePullEvery, or at once after RequestPull) takes a snapshot of each
// due source with internal/gitrepo, reads it with internal/repoformat and imports it with
// ImportRepo, in the sources' order, so that an earlier repository gets a code first. A pull
// that fails, at the fetch or because rigdepot.yaml cannot be read, is recorded on the source
// (last error, time) and changes nothing else: the commit, counts and time of the last good
// pull stay, and no resource is touched.
//
// A source's read-only token is sealed with the master key (bound to the source's id), never
// returned, and handed to git through its environment for https addresses only;
// SourcesRewrapper moves it to a new master key. Deleting a source keeps the resources it
// brought (their source becomes empty); the next source that has them takes them over.
//
// A resource that comes alone (an upload, a registration) is read without the rest of a
// repository: the codes it refers to are looked up among the published resources instead, with
// the reader's rules (it is refused when one is missing, or when an MCP server's database is
// not of its environment), the published resources are its peers, and the rules see the secrets
// the repositories marked shared (Options.SharedSecrets) as its repository's.
//
// # Environments, servers and databases
//
// They are resources like the others (imported, registered on the web, versioned, published).
// Their map entry (kind.Mapper) and what an MCP server is bound to (kind.Connector) are kept in
// Meta, so that the published peers of a check and the environment map (EnvTiers, and
// delivery's EnvMap) need no bundle. On the web, a password or key that is not a whole
// ${secret:NAME} is refused like any plain-text secret, and one in the "me" scope must be, or
// belong to, a dev environment (ErrPersonalEnvNotDev).
//
// # Platform overrides
//
// The repository's metadata suggests who gets a resource and how. A field changed on the
// platform (Configure) becomes an override: it takes effect at once, without a new version,
// and later changes of that field in the repository are reported (RepositoryDiffers), not
// applied, until the override is dropped.
//
// # Waivers
//
// A platform administrator may mark a must-fix finding of the suspected-secret rule as a false
// positive (Waive). The waiver is tied to the rule, the file and the finding's identifier,
// which follows the content of the line: when the line changes, the waiver no longer applies.
//
// # Writes
//
// Every write checks access (access.Service.CanIn, in the write's transaction), writes its
// audit entry in the same transaction and publishes its event (events.ResourceDraftUpdated,
// ResourcePublished, ResourceUpdated, ResourceDisabled, ResourceEnabled) once it has committed.
// A refused write is recorded in a transaction of its own. Audit entries are about the object
// kind "resource" with the resource's code as its id.
package catalog
