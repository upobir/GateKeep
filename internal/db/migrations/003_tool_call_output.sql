-- NULL output_file_path means delivery is not prepared yet; an empty path means inline.
ALTER TABLE tool_calls ADD COLUMN output_file_path TEXT;
ALTER TABLE tool_calls ADD COLUMN output_preview TEXT NOT NULL DEFAULT '';
ALTER TABLE tool_calls ADD COLUMN output_characters INTEGER NOT NULL DEFAULT 0;
