-- Optional tables with usage notes for LLMs describing corpus idiosyncrasies
-- (e.g. how `doc` and `text` structures and their attributes are used).
-- frodo-mcp works without them. The database user used by frodo-mcp needs
-- SELECT privilege on these tables.
--
-- A note applies to:
--   * the whole corpus     - `struct` and `attr` are NULL
--   * a structure          - `struct` is set, `attr` is NULL
--   * a structural attr.   - both `struct` and `attr` are set (e.g. `text` + `author`)
--
-- Notes shared by multiple corpora are organized into "conventions"
-- which are linked to corpora via `mcp_corpus_convention` (M:N).
-- Corpus-specific notes live in `mcp_corpus_note`.

CREATE TABLE mcp_convention (
  id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(100) NOT NULL UNIQUE,
  description TEXT COMMENT 'for maintainers, not shown to LLMs'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE mcp_convention_note (
  id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  convention_id INT NOT NULL,
  `struct` VARCHAR(63) NULL,
  attr VARCHAR(63) NULL,
  note TEXT NOT NULL,
  CONSTRAINT mcp_convention_note_convention_fk
    FOREIGN KEY (convention_id) REFERENCES mcp_convention(id) ON DELETE CASCADE,
  CONSTRAINT mcp_convention_note_attr_chk CHECK (attr IS NULL OR `struct` IS NOT NULL)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE mcp_corpus_convention (
  corpus_id VARCHAR(63) NOT NULL,
  convention_id INT NOT NULL,
  PRIMARY KEY (corpus_id, convention_id),
  CONSTRAINT mcp_corpus_convention_convention_fk
    FOREIGN KEY (convention_id) REFERENCES mcp_convention(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE mcp_corpus_note (
  id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  corpus_id VARCHAR(63) NOT NULL,
  `struct` VARCHAR(63) NULL,
  attr VARCHAR(63) NULL,
  note TEXT NOT NULL,
  INDEX mcp_corpus_note_corpus_idx (corpus_id),
  CONSTRAINT mcp_corpus_note_attr_chk CHECK (attr IS NULL OR `struct` IS NOT NULL)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
