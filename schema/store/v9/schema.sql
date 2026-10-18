-- Runtime schema v9: reversible Project registration lifecycle.
-- Archiving removes a Project from ordinary selection without deleting its files,
-- historical Sessions, Runs, Journal entries, or audit relationships.
ALTER TABLE projects
 ADD COLUMN status TEXT NOT NULL DEFAULT 'active'
 CHECK(status IN ('active', 'archived'));
CREATE INDEX idx_projects_status_updated
 ON projects(status, updated_at DESC, id);
