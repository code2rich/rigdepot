-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Rigdepot Authors
--
-- Environments (task ENV1-22).
--
-- secret_defs.shared: rigdepot.yaml marks the secret "shared: true", a
-- credential of an environment's account that a maintainer enters once.
-- Recorded at import so that a resource registered on the web is checked
-- with the same shared secrets as one in the repository. No value is
-- shared yet: that is the access module's (phase 2).

ALTER TABLE secret_defs ADD COLUMN shared BOOLEAN NOT NULL DEFAULT FALSE;
