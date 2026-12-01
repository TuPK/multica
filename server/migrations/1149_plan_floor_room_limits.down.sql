UPDATE plan SET limits = limits - 'floors' - 'rooms'
WHERE key IN ('free', 'pro', 'business', 'payg', 'enterprise', 'unlimited');
