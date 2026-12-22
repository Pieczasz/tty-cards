-- The accounts their owners deleted, as db.AnonymisedUsername names them.
-- restore_erasure_test.go in internal/repository holds both erasure files to eraseUser.
SELECT id FROM users WHERE username = 'deleted_' || replace(id::text, '-', '');
