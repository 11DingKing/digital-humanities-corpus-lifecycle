CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  email TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('archivist','researcher','annotator','ethics_reviewer')),
  password_hash TEXT NOT NULL,
  disabled_at TEXT,
  created_at TEXT NOT NULL
);
CREATE TABLE sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash TEXT NOT NULL UNIQUE,
  user_id INTEGER NOT NULL REFERENCES users(id),
  expires_at TEXT NOT NULL,
  revoked_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX sessions_active_idx ON sessions(token_hash, expires_at, revoked_at);
CREATE TABLE collection_batches (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  region TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('draft','open','sealed','archived')),
  annotation_quota INTEGER NOT NULL CHECK(annotation_quota > 0),
  research_deadline TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_by INTEGER NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE materials (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  batch_id INTEGER NOT NULL REFERENCES collection_batches(id),
  source_key TEXT NOT NULL,
  title TEXT NOT NULL,
  source_uri TEXT NOT NULL,
  checksum TEXT NOT NULL,
  language TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('active','isolated','withdrawn')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(batch_id, source_key),
  UNIQUE(batch_id, checksum)
);
CREATE INDEX materials_batch_status_idx ON materials(batch_id, status, id);
CREATE TABLE rights_grants (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  material_id INTEGER NOT NULL REFERENCES materials(id),
  scope TEXT NOT NULL,
  valid_from TEXT NOT NULL,
  valid_until TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('active','expired','revoked')),
  granted_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  CHECK(valid_until > valid_from)
);
CREATE INDEX rights_material_validity_idx ON rights_grants(material_id, status, valid_until);
CREATE TABLE text_versions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  material_id INTEGER NOT NULL REFERENCES materials(id),
  version_no INTEGER NOT NULL,
  content TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  parent_id INTEGER REFERENCES text_versions(id),
  status TEXT NOT NULL CHECK(status IN ('draft','frozen','superseded','isolated')),
  created_by INTEGER NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  UNIQUE(material_id, version_no),
  UNIQUE(material_id, content_hash)
);
CREATE TABLE annotation_assignments (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  version_id INTEGER NOT NULL REFERENCES text_versions(id),
  annotator_id INTEGER NOT NULL REFERENCES users(id),
  layer TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('assigned','in_progress','submitted','conflicted','accepted','rejected')),
  due_at TEXT NOT NULL,
  lock_version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(version_id, annotator_id, layer)
);
CREATE INDEX assignments_actor_status_idx ON annotation_assignments(annotator_id, status, due_at);
CREATE TABLE annotations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  assignment_id INTEGER NOT NULL REFERENCES annotation_assignments(id),
  span_start INTEGER NOT NULL,
  span_end INTEGER NOT NULL,
  label TEXT NOT NULL,
  value TEXT NOT NULL,
  revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  CHECK(span_start >= 0 AND span_end > span_start),
  UNIQUE(assignment_id, span_start, span_end, label, revision)
);
CREATE TABLE review_decisions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  assignment_id INTEGER NOT NULL REFERENCES annotation_assignments(id),
  reviewer_id INTEGER NOT NULL REFERENCES users(id),
  decision TEXT NOT NULL CHECK(decision IN ('accept','reject','needs_adjudication')),
  rationale TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE compute_jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  version_id INTEGER NOT NULL REFERENCES text_versions(id),
  algorithm TEXT NOT NULL,
  parameters_json TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('queued','running','retry_wait','succeeded','failed','cancelled')),
  attempts INTEGER NOT NULL DEFAULT 0,
  max_attempts INTEGER NOT NULL,
  lease_owner TEXT,
  lease_until TEXT,
  checkpoint TEXT NOT NULL DEFAULT '',
  result_json TEXT,
  last_error TEXT,
  next_attempt_at TEXT NOT NULL,
  lock_version INTEGER NOT NULL DEFAULT 1,
  created_by INTEGER NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX jobs_claim_idx ON compute_jobs(state, next_attempt_at, lease_until, id);
CREATE TABLE research_findings (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id INTEGER NOT NULL UNIQUE REFERENCES compute_jobs(id),
  title TEXT NOT NULL,
  claim_text TEXT NOT NULL,
  citation_key TEXT NOT NULL UNIQUE,
  lineage_json TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('draft','published','withdrawn')),
  withdrawal_reason TEXT,
  version INTEGER NOT NULL DEFAULT 1,
  created_by INTEGER NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE finding_citations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  finding_id INTEGER NOT NULL REFERENCES research_findings(id),
  citing_work TEXT NOT NULL,
  locator TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(finding_id, citing_work, locator)
);
CREATE TABLE audit_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_id INTEGER REFERENCES users(id),
  request_id TEXT NOT NULL,
  action TEXT NOT NULL,
  object_type TEXT NOT NULL,
  object_id INTEGER NOT NULL,
  result TEXT NOT NULL,
  details_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX audit_object_idx ON audit_events(object_type, object_id, id);
CREATE TABLE idempotency_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_id INTEGER NOT NULL REFERENCES users(id),
  method TEXT NOT NULL,
  path TEXT NOT NULL,
  idem_key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  response_code INTEGER NOT NULL,
  response_json TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(actor_id, method, path, idem_key)
);
