PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE goose_db_version (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT (datetime('now'))
	);
INSERT INTO goose_db_version VALUES(1,0,1,'2026-12-29 03:58:44');
INSERT INTO goose_db_version VALUES(2,1,1,'2026-12-29 03:58:44');
INSERT INTO goose_db_version VALUES(3,2,1,'2026-12-29 03:58:44');
INSERT INTO goose_db_version VALUES(4,3,1,'2026-12-29 03:58:44');
INSERT INTO goose_db_version VALUES(5,4,1,'2026-12-29 03:58:44');
INSERT INTO goose_db_version VALUES(6,5,1,'2026-12-29 03:58:44');
CREATE TABLE companies (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    short_name   TEXT NOT NULL DEFAULT '',
    usual_start  TEXT NOT NULL DEFAULT '',
    usual_finish TEXT NOT NULL DEFAULT '',
    brand_colour TEXT NOT NULL DEFAULT '#1F3A5F',
    archived_at  TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
) STRICT;
INSERT INTO companies VALUES('019b6700-0000-7000-8000-000000000001','Northside','NS','07:00','17:00','#1F3A5F',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    email         TEXT NOT NULL UNIQUE CHECK (email = lower(email)),
    -- Empty for a person who has no way to sign in.
    password_hash TEXT NOT NULL DEFAULT '',
    first_name    TEXT NOT NULL,
    last_name     TEXT NOT NULL DEFAULT '',
    job_title     TEXT NOT NULL DEFAULT '',
    short_name    TEXT NOT NULL DEFAULT '',
    time_zone     TEXT NOT NULL,
    is_owner      INTEGER NOT NULL DEFAULT 0 CHECK (is_owner IN (0, 1)),
    disabled_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
, signature TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(signature)), photo_quality TEXT NOT NULL DEFAULT 'standard') STRICT;
INSERT INTO users VALUES('01a2bff3-52b0-7328-b28e-96a9aff941c3','019b6700-0000-7000-8000-000000000001','owner@northside.example','','Amara','Osei','Area manager','AO','Europe/London',1,NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z','[]','standard');
INSERT INTO users VALUES('01a2bff3-52b0-7382-b4d5-9a3224b23788','019b6700-0000-7000-8000-000000000001','tom@northside.example','','Tom','Lindqvist','Site manager, fire warden','TL','Europe/London',0,NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z','[]','standard');
INSERT INTO users VALUES('01a2bff3-52b0-73bd-87ed-b4ad0ebb6652','019b6700-0000-7000-8000-000000000001','priya@northside.example','','Priya','Nair','Site manager','PN','Europe/London',0,NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z','[]','standard');
INSERT INTO users VALUES('01a2bff3-52b0-73ef-bfa1-6ced98a7ffb2','019b6700-0000-7000-8000-000000000001','joel@northside.example','','Joel','Marsh','Kiosk manager','JM','Europe/London',0,NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z','[]','standard');
CREATE TABLE sessions (
    token_hash   BLOB PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users (id),
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
) STRICT;
CREATE TABLE sign_in_attempts (
    email_hash   BLOB NOT NULL,
    address_hash BLOB NOT NULL,
    at           TEXT NOT NULL
) STRICT;
CREATE TABLE sites (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    name        TEXT NOT NULL,
    code        TEXT NOT NULL DEFAULT '',
    address     TEXT NOT NULL DEFAULT '',
    postcode    TEXT NOT NULL DEFAULT '',
    latitude    REAL,
    longitude   REAL,
    time_zone   TEXT NOT NULL,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
INSERT INTO sites VALUES('01a2bff3-52b0-715f-bf4d-05a572b1cd37','019b6700-0000-7000-8000-000000000001','Harbour Street','HS','12 Harbour Street','NT1 4HS',55.00999999999999802,-1.445999999999999953,'Europe/London',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
INSERT INTO sites VALUES('01a2bff3-52b0-7249-aa49-0e3358c99c4d','019b6700-0000-7000-8000-000000000001','Mill Road','MR','87 Mill Road','NT3 7MR',55.02300000000000324,-1.471999999999999976,'Europe/London',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
INSERT INTO sites VALUES('01a2bff3-52b0-72bf-aa1c-e70eb89fe842','019b6700-0000-7000-8000-000000000001','Station Kiosk','SK','Platform 2, Central Station','NT1 1CS',55.00600000000000022,-1.459000000000000074,'Europe/London',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
CREATE TABLE checklists (
    id                 TEXT PRIMARY KEY,
    company_id         TEXT NOT NULL REFERENCES companies (id),
    name               TEXT NOT NULL,
    current_version_id TEXT REFERENCES checklist_versions (id),
    archived_at        TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
) STRICT;
INSERT INTO checklists VALUES('01a2bff3-52ca-7e19-90d8-60eabfcb0eb8','019b6700-0000-7000-8000-000000000001','Food safety','01a2bff3-52ca-7e1d-970e-78afd515da6b',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
INSERT INTO checklists VALUES('01a2bff3-52cb-710d-ac2b-42d0fe3f6544','019b6700-0000-7000-8000-000000000001','Fire safety','01a2bff3-52cb-7111-b751-f9e3b59ff830',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
INSERT INTO checklists VALUES('01a2bff3-52cb-72a3-bebe-bbe899763d4d','019b6700-0000-7000-8000-000000000001','Opening checks','01a2bff3-52cb-72a4-9447-3d01a140378d',NULL,'2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
CREATE TABLE checklist_versions (
    id           TEXT PRIMARY KEY,
    checklist_id TEXT NOT NULL REFERENCES checklists (id),
    number       INTEGER NOT NULL,
    content      TEXT NOT NULL CHECK (json_valid(content)),
    published_at TEXT NOT NULL,
    UNIQUE (checklist_id, number)
) STRICT;
INSERT INTO checklist_versions VALUES('01a2bff3-52ca-7e1d-970e-78afd515da6b','01a2bff3-52ca-7e19-90d8-60eabfcb0eb8',1,'{"sections":[{"id":"01a2bff3-52b0-741a-80c9-68a867d7a293","name":"Cold storage","groups":[{"id":"01a2bff3-52b0-741e-bea5-f0cd78f92755","name":"","questions":[{"id":"01a2bff3-52b0-7424-8672-c18b5a13d5bf","text":"Fridge 1 at or below 5 °C","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-741f-9fc4-4622c560fe6a","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7422-846e-598235ffde4e","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52b0-7423-b92a-2398da10a139","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7422-846e-598235ffde4e"],"defaultFixer":"","defaultText":""},"tags":["Temperature control"],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7440-a00c-625869afa546","text":"Fridge 2 at or below 5 °C","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-743d-85f4-5ef11d3c5ec0","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-743e-a6ee-958cc9424502","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":true,"failsAudit":true},{"id":"01a2bff3-52b0-743f-b608-6edf79ef7cc5","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":true,"required":false,"answerIds":["01a2bff3-52b0-743e-a6ee-958cc9424502"],"defaultFixer":"","defaultText":"Get the fridge back to 5 °C or below."},"tags":["Temperature control"],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7449-98e0-2e52bb0ee9e1","text":"Freezer at or below -18 °C","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-7445-ac5b-4a0e57a91222","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7446-a82d-43216cd413cc","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7447-a1d1-111da03a0918","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7446-a82d-43216cd413cc"],"defaultFixer":"","defaultText":""},"tags":["Temperature control"],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7451-9f45-0577a4ac3f12","text":"Raw food stored below ready-to-eat food","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-744d-9c4c-a8d54551fdeb","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-744e-86d1-4334ebca7649","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52b0-744f-b05b-1990c43f3edb","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-744e-86d1-4334ebca7649"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7456-ab6f-9cacc349c891","text":"Nothing stored on the fridge floor","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-7452-8285-d2ba0b7af214","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7453-9f79-81a47a06122e","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7455-90cd-e326e77719c5","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7453-9f79-81a47a06122e"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52b0-7459-bfd2-ed43d4c2464b","name":"Hand washing","groups":[{"id":"01a2bff3-52b0-745d-b4c4-ca490cdf2658","name":"","questions":[{"id":"01a2bff3-52b0-7462-9f11-e509a2f4ec52","text":"Hot water, soap and towels at every sink","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-745e-9a64-0c214da1fb11","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-745f-894b-64c46008e18d","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7461-80fa-0bab5e1fc99e","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-745f-894b-64c46008e18d"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7467-8b8d-dcfa0974732a","text":"Hand sinks clear and used only for hands","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-7463-9a83-d903e09c2afc","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7465-9a6e-13cdd2fdc674","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7466-82b8-aa1fdded54b6","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7465-9a6e-13cdd2fdc674"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-746c-8c88-4d978db0203a","text":"Staff wash hands between tasks","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-7468-b623-1272426c7df1","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7469-886a-6086ca5c2902","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-746a-abc9-1df7c4042ec2","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7469-886a-6086ca5c2902"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7471-9057-1c3979fc25b4","text":"Cuts covered with blue plasters","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-746d-9188-63587f6bd877","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-746e-975e-d19c6600f301","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7470-9ef0-28103c54f7e3","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-746e-975e-d19c6600f301"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52b0-7474-9bec-57f0a4037794","name":"Food prep","groups":[{"id":"01a2bff3-52b0-7475-adb8-54a205fd6600","name":"","questions":[{"id":"01a2bff3-52b0-747a-9add-2c9a3ca57fdd","text":"Boards and knives clean and undamaged","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-7476-813e-996b003e076a","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7478-af70-b5e2ebb1bdf2","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7479-aa55-90a5bbc55c28","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-7478-af70-b5e2ebb1bdf2"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7480-b40c-f5a6d3a86e56","text":"Opened food labelled with date and time","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-747c-9de1-12d14ba89809","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-747d-afd4-79742061d2b4","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":true,"failsAudit":false},{"id":"01a2bff3-52b0-747e-9dd9-833476eb9fae","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":true,"required":false,"answerIds":["01a2bff3-52b0-747d-afd4-79742061d2b4"],"defaultFixer":"","defaultText":"Label the opened food with the date and time, or throw it away."},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7486-910e-1f9f3dd5e2a8","text":"Allergen sheet up to date and on display","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"Check it lists every dish on the menu today and hangs where customers can read it.","picture":"01a2bff3-52b4-74ce-87c3-45c7c6e7610a","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-7481-925b-6a9578f8d0bb","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-7484-87f4-8611c143b6a3","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52b0-7485-bbb1-24150859e3d2","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":true,"required":false,"answerIds":["01a2bff3-52b0-7484-87f4-8611c143b6a3"],"defaultFixer":"","defaultText":"Update the allergen sheet and put it back on display."},"tags":["Allergens"],"links":[],"emailOnFail":""}]},{"id":"01a2bff3-52b0-7488-9084-3ced884506cc","name":"Cooking and cooling","questions":[{"id":"01a2bff3-52b0-748d-b1c2-ed565e890036","text":"Hot food held at 63 °C or above","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-7489-a012-3fe28eca71dc","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-748a-800e-84ea24963c5f","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52b0-748c-a677-42fa2522f161","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-748a-800e-84ea24963c5f"],"defaultFixer":"","defaultText":""},"tags":["Temperature control"],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-7491-99e5-ced0e564c56c","text":"Cooked food cooled within 90 minutes","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-748e-89c3-440d4ad2f192","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-748f-bbc8-80b4a042b3b8","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":true,"failsAudit":false},{"id":"01a2bff3-52b0-7490-aa2c-d1b47f02ec56","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":true,"required":false,"answerIds":["01a2bff3-52b0-748f-bbc8-80b4a042b3b8"],"defaultFixer":"","defaultText":"Throw the food away and cool the next batch in shallow trays."},"tags":["Temperature control"],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52b0-7497-a8bb-2ccffdc12119","name":"Cleaning","groups":[{"id":"01a2bff3-52b0-7498-ab60-58714224e4b7","name":"","questions":[{"id":"01a2bff3-52b0-749f-82b5-67e5331f1e74","text":"Cleaning schedule signed for yesterday","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-749b-8441-c42ed0a44d32","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-749c-823b-118ccef043bc","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-749d-bb3e-a5b15305aa6f","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-749c-823b-118ccef043bc"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-74a4-80c1-ca1da0bd99a5","text":"Floors clean and undamaged","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-74a0-8170-b902aee729ec","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-74a1-8fad-33422b3b85da","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-74a3-94af-d9aabf0c88f3","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-74a1-8fad-33422b3b85da"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-74a9-8ad8-e9634eb5193e","text":"Bins emptied and lids closed","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52b0-74a5-be70-beb7b88cd6ff","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-74a7-a175-9adecffb55e3","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-74a8-91fe-b232773d0be4","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-74a7-a175-9adecffb55e3"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52b0-74af-8d4d-555080f40166","text":"No sign of pests","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52b0-74ab-837c-e0e2a4dd09e5","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52b0-74ac-aabf-d5b04da635f5","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52b0-74ad-af32-9d1aba71576e","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52b0-74ac-aabf-d5b04da635f5"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]}]}','2027-01-11T07:00:00.000Z');
INSERT INTO checklist_versions VALUES('01a2bff3-52cb-7111-b751-f9e3b59ff830','01a2bff3-52cb-710d-ac2b-42d0fe3f6544',1,'{"sections":[{"id":"01a2bff3-52cb-7075-81ef-7055e51072f6","name":"Exits and doors","groups":[{"id":"01a2bff3-52cb-7079-ae7a-f1c5e2f00c82","name":"","questions":[{"id":"01a2bff3-52cb-707e-9cc1-2c8251a0ecda","text":"Exit routes clear","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52cb-707a-89db-affa1874cbc2","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-707b-920f-7bc67c8c328f","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52cb-707d-ba09-5f0ef00bdf8c","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-707b-920f-7bc67c8c328f"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7084-aecc-1fe32b104daf","text":"Fire doors close fully on their own","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52cb-7080-9384-21864f2fffd5","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7081-a142-013dcdab0e43","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52cb-7082-89c8-4a9d9b881bbe","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7081-a142-013dcdab0e43"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7089-b570-959d3ea94f81","text":"Exit doors open easily","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":true,"answers":[{"id":"01a2bff3-52cb-7085-bf42-875f6c698224","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7086-acf7-addb832dd5b3","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":true},{"id":"01a2bff3-52cb-7088-a297-b497f77a2980","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7086-acf7-addb832dd5b3"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7096-ad5c-e067ce9315dc","text":"Exit signs lit","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-708c-843f-1f09e51a7cbf","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7094-8bbf-f629d2f69196","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7095-8b34-e61b116be93c","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7094-8bbf-f629d2f69196"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52cb-7098-b8e4-f5414b9f82c4","name":"Equipment","groups":[{"id":"01a2bff3-52cb-7099-9d1b-9e55fb60c0f2","name":"","questions":[{"id":"01a2bff3-52cb-709e-9eae-f9657bbd191e","text":"Extinguishers in place and in date","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-709a-a5d4-86bd4f6ae159","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-709c-9dfc-e669241966e5","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-709d-9680-0c89d7142202","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-709c-9dfc-e669241966e5"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-70a4-b38b-9e2cd2c0b6ec","text":"Fire blanket in place and in date","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-70a0-8569-d3dc0cff6c15","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70a1-ab77-ca31b8e64f8f","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70a2-bf72-779815713cf8","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-70a1-ab77-ca31b8e64f8f"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-70a8-885b-f0bb023d607d","text":"Smoke alarms tested this month","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-70a5-8bbb-3c4e26612476","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70a6-9133-2ff2648646e9","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70a7-ae65-5dde6f14f5aa","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-70a6-9133-2ff2648646e9"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52cb-70ab-bd3d-5c8339d3ab84","name":"People and records","groups":[{"id":"01a2bff3-52cb-70ac-ae9a-eecc62fce64c","name":"","questions":[{"id":"01a2bff3-52cb-70b1-bb29-36b99402de6b","text":"Fire warden on shift","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-70ad-ae37-44c11cb72f28","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70af-a35a-46f0909b3e82","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70b0-8d3f-c880b1b50c54","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-70af-a35a-46f0909b3e82"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-70b7-a4a5-05808ddf33b9","text":"Fire drill held in the last 6 months","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-70b3-8023-462a74c6b3ad","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70b4-8e4f-9ba11f83d57e","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70b5-b161-6cfaddfe3a1c","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-70b4-8e4f-9ba11f83d57e"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-70bc-b04c-712a7ea44d7d","text":"Fire log up to date","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-70b8-9f36-ed02e2c78ace","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70b9-91ef-66d6c1f2f696","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-70bb-91a3-a85b0ee6e1ca","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-70b9-91ef-66d6c1f2f696"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]}]}','2027-01-11T07:00:00.000Z');
INSERT INTO checklist_versions VALUES('01a2bff3-52cb-72a4-9447-3d01a140378d','01a2bff3-52cb-72a3-bebe-bbe899763d4d',1,'{"sections":[{"id":"01a2bff3-52cb-71fb-9f7b-aef7941bf3a8","name":"Doors and lights","groups":[{"id":"01a2bff3-52cb-71fc-a231-245fb5e79c77","name":"","questions":[{"id":"01a2bff3-52cb-7203-ac11-dfb736f352bc","text":"Doors and shutters unlocked and undamaged","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-71ff-8cea-2d5c35ec12ba","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7200-9fb9-11d29d94b94e","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7201-b6fd-2ad82c486f2e","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7200-9fb9-11d29d94b94e"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7208-a565-b3a47bc36a0e","text":"Lights working in every room","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7204-8329-1ea73b2586b6","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7205-b25e-be2f533ee0b7","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7207-8076-80178554f071","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7205-b25e-be2f533ee0b7"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-720d-9245-e0f29942c748","text":"Alarm off and no overnight faults","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7209-821b-8e336b8180a4","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-720b-a7e1-e534b54abc5d","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-720c-95a4-2dc28593fa23","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-720b-a7e1-e534b54abc5d"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7215-b089-81889a3d72a8","text":"Delivery area clear","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-720f-bd71-6e912eb54101","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7213-ba3b-9aaebaa1c65d","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7214-8498-76f355ba4325","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7213-ba3b-9aaebaa1c65d"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52cb-7217-a22b-537dfc4028af","name":"Kitchen","groups":[{"id":"01a2bff3-52cb-7218-bfae-77a7cf105b41","name":"","questions":[{"id":"01a2bff3-52cb-721c-b448-ddef768e7723","text":"Worktops wiped down before use","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7219-88e2-fbdf3cddc17d","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-721a-b2bc-e8c06b3ad769","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-721b-8d00-c4b8502d82b4","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-721a-b2bc-e8c06b3ad769"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7220-a574-821f8e2474bb","text":"Fridges and freezers running","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-721d-bf20-b671fe1b1fea","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-721e-b609-80169431b0e3","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-721f-9bd3-76461a2b52e4","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-721e-b609-80169431b0e3"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-722e-a133-0529a4a04990","text":"Clean aprons and cloths ready","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-722a-9409-1d05255855e1","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-722b-91f9-f814ed93a230","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-722c-9a33-0ae994ba41f4","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-722b-91f9-f814ed93a230"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7233-a528-d4a83248408c","text":"Hand sinks stocked with soap and towels","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-722f-9501-97f7dd441f35","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7230-9f1b-4d2229e4ced9","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7232-9dc1-c77e903e8766","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7230-9f1b-4d2229e4ced9"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7238-a49b-c743bfa75634","text":"Oven and hob working","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7234-a695-3f7f7b8c8fd3","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7236-bbcc-5fd678732e05","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7237-9386-9cc106385a15","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7236-bbcc-5fd678732e05"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]},{"id":"01a2bff3-52cb-723a-b753-57bfd31bdadf","name":"Front of house","groups":[{"id":"01a2bff3-52cb-723b-9ceb-7e2eadb73b7e","name":"","questions":[{"id":"01a2bff3-52cb-7240-a81f-1a42d5f5d83a","text":"Counter and tables clean","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-723c-a4f8-3ddad2c1b4f1","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-723e-83b8-191106820249","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-723f-8ad2-adb138ff5379","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-723e-83b8-191106820249"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-7246-b7e0-aabf3b09765b","text":"Prices and menu up to date","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7242-9114-70914d956873","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7243-aaf6-a779d1828246","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7244-9410-862abdaa4ae7","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7243-aaf6-a779d1828246"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""},{"id":"01a2bff3-52cb-724a-afb8-ff2ac77bb7f9","text":"Card reader and till working","type":"buttons","required":true,"active":true,"weight":1,"colour":"","help":"","picture":"","defaultAnswer":"","defaultComment":"","critical":false,"answers":[{"id":"01a2bff3-52cb-7247-8560-8e54b0792f42","name":"Pass","score":100,"colour":"#2E6B4F","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7248-b0d1-683af8e209f5","name":"Fail","score":0,"colour":"#A8322A","countsAsFailed":true,"commentRequired":false,"photoRequired":false,"failsAudit":false},{"id":"01a2bff3-52cb-7249-94a4-ebb8394c70b7","name":"N/A","score":null,"colour":"#56606E","countsAsFailed":false,"commentRequired":false,"photoRequired":false,"failsAudit":false}],"min":null,"max":null,"unit":"","action":{"on":false,"required":false,"answerIds":["01a2bff3-52cb-7248-b0d1-683af8e209f5"],"defaultFixer":"","defaultText":""},"tags":[],"links":[],"emailOnFail":""}]}]}]}','2027-01-11T07:00:00.000Z');
CREATE TABLE audits (
    id                   TEXT PRIMARY KEY,
    company_id           TEXT NOT NULL REFERENCES companies (id),
    checklist_version_id TEXT NOT NULL REFERENCES checklist_versions (id),
    site_id              TEXT NOT NULL REFERENCES sites (id),
    auditor_id           TEXT NOT NULL REFERENCES users (id),
    -- The day at the site, such as 2027-01-12.
    audit_date           TEXT NOT NULL,
    status               TEXT NOT NULL DEFAULT 'in_progress',
    summary              TEXT NOT NULL DEFAULT '',
    -- The strokes as JSON. Empty when the person typed their name instead.
    signature            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(signature)),
    signed_name          TEXT NOT NULL DEFAULT '',
    signed_at            TEXT,
    started_at           TEXT NOT NULL,
    finished_at          TEXT,
    rev                  INTEGER NOT NULL,
    -- The result, kept up to date with every answer and fixed when the audit is finished.
    score                INTEGER,
    result               TEXT NOT NULL,
    passed               INTEGER NOT NULL,
    failed               INTEGER NOT NULL,
    not_applicable       INTEGER NOT NULL,
    unanswered           INTEGER NOT NULL,
    -- The ids of the questions whose answer fails the audit, and the result of each section, as JSON.
    critical             TEXT NOT NULL CHECK (json_valid(critical)),
    sections             TEXT NOT NULL CHECK (json_valid(sections)),
    -- The names, brand colour and actions as they were at finish, as JSON. Null while in progress.
    snapshot             TEXT CHECK (json_valid(snapshot)),
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
) STRICT;
INSERT INTO audits VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','019b6700-0000-7000-8000-000000000001','01a2bff3-52cb-7111-b751-f9e3b59ff830','01a2bff3-52b0-715f-bf4d-05a572b1cd37','01a2bff3-52b0-7328-b28e-96a9aff941c3','2027-01-12','finished','','[]','Amara Osei','2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z',1,90,'passed',9,1,0,0,'[]','[{"id":"01a2bff3-52cb-7075-81ef-7055e51072f6","score":100,"result":"passed","passed":4,"failed":0,"notApplicable":0,"unanswered":0,"critical":[]},{"id":"01a2bff3-52cb-7098-b8e4-f5414b9f82c4","score":100,"result":"passed","passed":3,"failed":0,"notApplicable":0,"unanswered":0,"critical":[]},{"id":"01a2bff3-52cb-70ab-bd3d-5c8339d3ab84","score":67,"result":"passed","passed":2,"failed":1,"notApplicable":0,"unanswered":0,"critical":[]}]','{"company":{"id":"019b6700-0000-7000-8000-000000000001","name":"Northside","shortName":"NS","usualStart":"07:00","usualFinish":"17:00","brandColour":"#1F3A5F"},"checklistName":"Fire safety","site":{"id":"01a2bff3-52b0-715f-bf4d-05a572b1cd37","name":"Harbour Street","code":"HS","address":"12 Harbour Street","postcode":"NT1 4HS","latitude":55.01,"longitude":-1.446,"timeZone":"Europe/London"},"auditor":{"id":"01a2bff3-52b0-7328-b28e-96a9aff941c3","name":"Amara Osei","jobTitle":"Area manager"},"actions":[],"files":[]}','2027-01-11T07:00:00.000Z','2027-01-11T07:00:00.000Z');
CREATE TABLE answers (
    audit_id    TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    question_id TEXT NOT NULL,
    -- JSON: text, a number, or null when the answer was cleared.
    value       TEXT NOT NULL CHECK (json_valid(value)),
    comment     TEXT NOT NULL DEFAULT '',
    rev         INTEGER NOT NULL,
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (audit_id, question_id)
) STRICT, WITHOUT ROWID;
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-707e-9cc1-2c8251a0ecda','"01a2bff3-52cb-707a-89db-affa1874cbc2"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-7084-aecc-1fe32b104daf','"01a2bff3-52cb-7080-9384-21864f2fffd5"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-7089-b570-959d3ea94f81','"01a2bff3-52cb-7085-bf42-875f6c698224"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-7096-ad5c-e067ce9315dc','"01a2bff3-52cb-708c-843f-1f09e51a7cbf"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-709e-9eae-f9657bbd191e','"01a2bff3-52cb-709a-a5d4-86bd4f6ae159"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-70a4-b38b-9e2cd2c0b6ec','"01a2bff3-52cb-70a0-8569-d3dc0cff6c15"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-70a8-885b-f0bb023d607d','"01a2bff3-52cb-70a5-8bbb-3c4e26612476"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-70b1-bb29-36b99402de6b','"01a2bff3-52cb-70ad-ae37-44c11cb72f28"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-70b7-a4a5-05808ddf33b9','"01a2bff3-52cb-70b3-8023-462a74c6b3ad"','',1,'2027-01-11T07:00:00.000Z');
INSERT INTO answers VALUES('01a2bff3-52cb-7df6-876b-73fba199979a','01a2bff3-52cb-70bc-b04c-712a7ea44d7d','"01a2bff3-52cb-70b9-91ef-66d6c1f2f696"','',1,'2027-01-11T07:00:00.000Z');
CREATE TABLE actions (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    audit_id      TEXT NOT NULL REFERENCES audits (id),
    question_id   TEXT NOT NULL,
    text          TEXT NOT NULL,
    -- Who fixes it: a person here, or the email of someone outside.
    fixer_user_id TEXT REFERENCES users (id),
    fixer_email   TEXT,
    priority      TEXT NOT NULL,
    due_date      TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open',
    rev           INTEGER NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    CHECK ((fixer_user_id IS NULL) <> (fixer_email IS NULL))
) STRICT;
CREATE TABLE removed_audits (
    company_id TEXT NOT NULL REFERENCES companies (id),
    id         TEXT NOT NULL,
    removed_at TEXT NOT NULL,
    PRIMARY KEY (company_id, id)
) STRICT, WITHOUT ROWID;
CREATE TABLE jobs (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    -- Says what the job is about, so that asking twice makes one job.
    key        TEXT NOT NULL UNIQUE,
    payload    TEXT NOT NULL CHECK (json_valid(payload)),
    run_at     TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    done_at    TEXT,
    created_at TEXT NOT NULL
) STRICT;
INSERT INTO jobs VALUES('01a2bff3-52cd-7c19-8722-aa54acb248c9','report','report:01a2bff3-52cb-7df6-876b-73fba199979a','{"companyId":"019b6700-0000-7000-8000-000000000001","auditId":"01a2bff3-52cb-7df6-876b-73fba199979a"}','2027-01-11T07:00:00.000Z',0,'',NULL,'2027-01-11T07:00:00.000Z');
CREATE TABLE storages (
    id         TEXT PRIMARY KEY,
    provider       TEXT NOT NULL,
    created_at TEXT NOT NULL
, company_id TEXT REFERENCES companies (id), name TEXT NOT NULL DEFAULT '', settings TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings)), secret BLOB, active INTEGER NOT NULL DEFAULT 0, retired_at TEXT) STRICT;
INSERT INTO storages VALUES('local','local','2026-12-29T03:58:44.368Z',NULL,'','{}',NULL,0,NULL);
CREATE TABLE files (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    -- photo and attachment belong to an audit, picture to a question of a checklist.
    kind        TEXT NOT NULL CHECK (kind IN ('photo', 'attachment', 'picture')),
    -- Not a foreign key: the row stays, archived, when its audit is removed.
    audit_id    TEXT,
    question_id TEXT NOT NULL,
    action_id   TEXT,
    name        TEXT NOT NULL,
    -- The size and the SHA-256 are of the file as the phone sends it. The width and height are of the full copy.
    type        TEXT NOT NULL,
    size        INTEGER NOT NULL,
    sha256      TEXT NOT NULL,
    width       INTEGER NOT NULL DEFAULT 0,
    height      INTEGER NOT NULL DEFAULT 0,
    -- What was drawn on it, as JSON, in the photo's own coordinates.
    marks       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(marks)),
    taken_at    TEXT NOT NULL,
    -- Null until the content has arrived.
    storage_id  TEXT REFERENCES storages (id),
    stored_at   TEXT,
    created_by  TEXT NOT NULL REFERENCES users (id),
    rev         INTEGER NOT NULL,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
INSERT INTO files VALUES('01a2bff3-52b4-74ce-87c3-45c7c6e7610a','019b6700-0000-7000-8000-000000000001','picture',NULL,'01a2bff3-52b0-7486-910e-1f9f3dd5e2a8',NULL,'Example picture.png','image/jpeg',7443,'4280dfb8d2e07365dc6855c6c8b154e5aa2afd66bc60d20e4d676438e4f5d8c3',640,480,'[]','2026-12-29T03:58:44.426Z','local','2026-12-29T03:58:44.426Z','01a2bff3-52b0-7328-b28e-96a9aff941c3',1,NULL,'2026-12-29T03:58:44.426Z','2026-12-29T03:58:44.426Z');
CREATE TABLE file_copies (
    file_id    TEXT NOT NULL REFERENCES files (id),
    copy       TEXT NOT NULL CHECK (copy IN ('full', 'report', 'thumb')),
    storage_id TEXT NOT NULL REFERENCES storages (id),
    key        TEXT NOT NULL,
    type       TEXT NOT NULL,
    size       INTEGER NOT NULL,
    sha256     TEXT NOT NULL,
    PRIMARY KEY (file_id, copy)
) STRICT, WITHOUT ROWID;
INSERT INTO file_copies VALUES('01a2bff3-52b4-74ce-87c3-45c7c6e7610a','full','local','files/0a/01a2bff3-52b4-74ce-87c3-45c7c6e7610a/full-E4N54TZEQ3HFDDB4KH6EBO2HZR.jpg','image/jpeg',25039,'1e6c819fbf0db185bae5f26fe4cad88608031d33573818c0230806ff47c066a8');
INSERT INTO file_copies VALUES('01a2bff3-52b4-74ce-87c3-45c7c6e7610a','report','local','files/0a/01a2bff3-52b4-74ce-87c3-45c7c6e7610a/report-UARDHSP7NE32HO46JDQW3BHJUY.jpg','image/jpeg',20528,'35b7ab5a75f9e8d3a30b53b27e238af2ae84f86fe5b7ab114a28d30d7c87d6ff');
INSERT INTO file_copies VALUES('01a2bff3-52b4-74ce-87c3-45c7c6e7610a','thumb','local','files/0a/01a2bff3-52b4-74ce-87c3-45c7c6e7610a/thumb-M6NP22DDVZB2JGMKH2I55XKLXA.jpg','image/jpeg',7029,'07c994e93cca1355c0226c8280fb9ea037d950a7785a12dd3c33134fb4473c06');
CREATE TABLE connections (
    company_id TEXT NOT NULL REFERENCES companies (id),
    kind       TEXT NOT NULL CHECK (kind IN ('mail')),
    -- What is not secret, as JSON.
    settings   TEXT NOT NULL CHECK (json_valid(settings)),
    -- The password, encrypted with a key that is not in the database. Null when there is none.
    secret     BLOB,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (company_id, kind)
) STRICT;
CREATE TABLE report_settings (
    checklist_id    TEXT PRIMARY KEY REFERENCES checklists (id),
    company_id      TEXT NOT NULL REFERENCES companies (id),
    site_recipients INTEGER NOT NULL,
    -- Lists of addresses, as JSON.
    "to"            TEXT NOT NULL CHECK (json_valid("to")),
    cc              TEXT NOT NULL CHECK (json_valid(cc)),
    bcc             TEXT NOT NULL CHECK (json_valid(bcc)),
    subject         TEXT NOT NULL,
    message         TEXT NOT NULL,
    attach_pdf      INTEGER NOT NULL,
    highlights      INTEGER NOT NULL,
    combined        INTEGER NOT NULL,
    updated_at      TEXT NOT NULL
) STRICT;
CREATE TABLE site_recipients (
    site_id    TEXT NOT NULL REFERENCES sites (id),
    company_id TEXT NOT NULL REFERENCES companies (id),
    kind       TEXT NOT NULL CHECK (kind IN ('to', 'cc', 'bcc')),
    email      TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (site_id, email)
) STRICT;
INSERT INTO site_recipients VALUES('01a2bff3-52b0-715f-bf4d-05a572b1cd37','019b6700-0000-7000-8000-000000000001','to','tom@northside.example');
INSERT INTO site_recipients VALUES('01a2bff3-52b0-715f-bf4d-05a572b1cd37','019b6700-0000-7000-8000-000000000001','cc','office@northside.example');
INSERT INTO site_recipients VALUES('01a2bff3-52b0-7249-aa49-0e3358c99c4d','019b6700-0000-7000-8000-000000000001','to','priya@northside.example');
INSERT INTO site_recipients VALUES('01a2bff3-52b0-7249-aa49-0e3358c99c4d','019b6700-0000-7000-8000-000000000001','cc','office@northside.example');
INSERT INTO site_recipients VALUES('01a2bff3-52b0-72bf-aa1c-e70eb89fe842','019b6700-0000-7000-8000-000000000001','to','joel@northside.example');
INSERT INTO site_recipients VALUES('01a2bff3-52b0-72bf-aa1c-e70eb89fe842','019b6700-0000-7000-8000-000000000001','cc','office@northside.example');
CREATE TABLE sends (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    audit_id   TEXT NOT NULL REFERENCES audits (id),
    created_by TEXT NOT NULL REFERENCES users (id),
    subject    TEXT NOT NULL,
    message    TEXT NOT NULL,
    -- How the checklist was mailed when the send came in, so that a retry says the same as the first try.
    attach_pdf INTEGER NOT NULL,
    highlights INTEGER NOT NULL,
    combined   INTEGER NOT NULL,
    -- saved is a file on disk, for when there is no mail server.
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'saved', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- Why the last try failed, in our own words.
    last_error TEXT NOT NULL DEFAULT '',
    sent_at    TEXT,
    created_at TEXT NOT NULL
) STRICT;
CREATE TABLE send_recipients (
    send_id    TEXT NOT NULL REFERENCES sends (id),
    email      TEXT NOT NULL COLLATE NOCASE,
    kind       TEXT NOT NULL CHECK (kind IN ('to', 'cc', 'bcc')),
    -- The order they were given in.
    place      INTEGER NOT NULL,
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'saved', 'failed')),
    last_error TEXT NOT NULL DEFAULT '',
    -- Set before the email is handed over and cleared by the answer. One that stays may have arrived.
    handed_at  TEXT,
    PRIMARY KEY (send_id, email)
) STRICT, WITHOUT ROWID;
CREATE TABLE storage_moves (
    company_id TEXT PRIMARY KEY REFERENCES companies (id),
    -- Another one after each start, so that a job of an earlier start does nothing.
    run        TEXT NOT NULL,
    from_id    TEXT NOT NULL REFERENCES storages (id),
    to_id      TEXT NOT NULL REFERENCES storages (id),
    status     TEXT NOT NULL CHECK (status IN ('running', 'stopped', 'done')),
    -- Why it stopped or waits, in our own words. Empty when the owner stopped it.
    reason     TEXT NOT NULL DEFAULT '',
    moved      INTEGER NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
CREATE TABLE storage_move_failures (
    company_id TEXT NOT NULL REFERENCES companies (id),
    file_id    TEXT NOT NULL REFERENCES files (id),
    reason     TEXT NOT NULL,
    PRIMARY KEY (company_id, file_id)
) STRICT, WITHOUT ROWID;
INSERT INTO sqlite_sequence VALUES('goose_db_version',6);
CREATE TRIGGER checklist_versions_no_update BEFORE UPDATE ON checklist_versions
BEGIN
    SELECT RAISE(ABORT, 'a published checklist version never changes');
END;
CREATE TRIGGER checklist_versions_no_delete BEFORE DELETE ON checklist_versions
BEGIN
    SELECT RAISE(ABORT, 'a published checklist version is never deleted');
END;
CREATE INDEX users_company ON users (company_id);
CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);
CREATE INDEX sign_in_attempts_email ON sign_in_attempts (email_hash, at);
CREATE INDEX sign_in_attempts_address ON sign_in_attempts (address_hash, at);
CREATE INDEX sign_in_attempts_at ON sign_in_attempts (at);
CREATE INDEX sites_company ON sites (company_id);
CREATE INDEX checklists_company ON checklists (company_id);
CREATE INDEX audits_company_date ON audits (company_id, audit_date DESC, started_at DESC, id DESC);
CREATE INDEX audits_site ON audits (site_id);
CREATE INDEX actions_audit ON actions (audit_id);
CREATE INDEX actions_company_due ON actions (company_id, status, due_date);
CREATE INDEX jobs_waiting ON jobs (kind, run_at) WHERE done_at IS NULL;
CREATE INDEX files_audit ON files (audit_id);
CREATE INDEX files_company ON files (company_id);
CREATE INDEX report_settings_company ON report_settings (company_id);
CREATE INDEX site_recipients_company ON site_recipients (company_id);
CREATE INDEX sends_audit ON sends (audit_id, created_at);
CREATE UNIQUE INDEX storages_active ON storages (company_id) WHERE active = 1;
CREATE INDEX file_copies_storage ON file_copies (storage_id, file_id);
COMMIT;
