package store

// NextSite is the number a new site gets, as SQL: one past every number ever given. A removed site's
// number stays taken, because its data is cleared by number, again a day after it went.
const NextSite = `(SELECT 1 + max(coalesce((SELECT max(id) FROM projects), 0), coalesce((SELECT max(project_id) FROM purge_queue), 0)))`
