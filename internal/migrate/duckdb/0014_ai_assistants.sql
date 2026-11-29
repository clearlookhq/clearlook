-- 0014_ai_assistants.sql: the AI Assistants channel (PRD 9.6, row 9). Visits that came from an AI
-- assistant were Referral (or Organic Search for Gemini); they move to their own channel. Paid,
-- email and affiliate visits keep theirs, as the rule order says.
UPDATE events SET channel = 'AI Assistants'
WHERE event = '$pageview'
  AND channel IN ('Referral', 'Organic Search', 'Organic Social')
  AND (
    regexp_matches(lower(referrer_domain || '.'), '(^|\.)(chatgpt\.com|chat\.openai\.com|openai\.com|claude\.ai|perplexity\.ai|gemini\.google\.com|bard\.google\.com|copilot\.microsoft\.com|copilot\.com|you\.com|phind\.com|poe\.com|meta\.ai|chat\.deepseek\.com|deepseek\.com|grok\.com|chat\.mistral\.ai|kimi\.com)\.$')
    OR regexp_matches(lower(coalesce(utm_source, '') || '.'), '(^|\.)(chatgpt\.com|chat\.openai\.com|openai\.com|claude\.ai|perplexity\.ai|gemini\.google\.com|bard\.google\.com|copilot\.microsoft\.com|copilot\.com|you\.com|phind\.com|poe\.com|meta\.ai|chat\.deepseek\.com|deepseek\.com|grok\.com|chat\.mistral\.ai|kimi\.com)\.$')
  );
