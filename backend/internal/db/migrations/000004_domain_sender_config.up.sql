-- Add sender_config column to domains table
ALTER TABLE domains ADD COLUMN sender_config TEXT DEFAULT '{}';
