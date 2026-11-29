-- 0063_geo_places.sql: where each city is, for the Map (states, provinces and cities). Filled by
-- capture from the city file the first time a city is seen; positions are public facts about a
-- city (rounded to about a kilometre), never about a visitor. Shared by every project.
CREATE TABLE geo_places (
  country TEXT NOT NULL,
  region  TEXT NOT NULL DEFAULT '',
  city    TEXT NOT NULL,
  lat     REAL NOT NULL,
  lon     REAL NOT NULL,
  PRIMARY KEY (country, region, city)
);
