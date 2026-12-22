-- What the application's eraseUser does, for every id in the temporary table "erased".
DELETE FROM public_keys USING erased WHERE user_id = erased.id;
DELETE FROM rankings USING erased WHERE user_id = erased.id;
UPDATE users
   SET username = 'deleted_' || replace(users.id::text, '-', ''), last_seen_at = NULL, updated_at = now()
  FROM erased
 WHERE users.id = erased.id;
