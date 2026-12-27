package courses

// sqlSchema — учебная база орбитальной станции.
const sqlSchema = `
CREATE TABLE ships (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, class TEXT NOT NULL,
  capacity INTEGER NOT NULL, launched INTEGER);
CREATE TABLE crew (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, role TEXT NOT NULL,
  salary INTEGER NOT NULL, ship_id INTEGER REFERENCES ships(id),
  boss_id INTEGER REFERENCES crew(id), hired TEXT NOT NULL);
CREATE TABLE planets (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, distance REAL NOT NULL, habitable INTEGER NOT NULL);
CREATE TABLE missions (
  id INTEGER PRIMARY KEY, title TEXT NOT NULL, ship_id INTEGER NOT NULL REFERENCES ships(id),
  planet_id INTEGER NOT NULL REFERENCES planets(id), status TEXT NOT NULL,
  started TEXT NOT NULL, cost INTEGER);
CREATE TABLE mission_crew (
  mission_id INTEGER NOT NULL REFERENCES missions(id), crew_id INTEGER NOT NULL REFERENCES crew(id),
  hours INTEGER NOT NULL, PRIMARY KEY (mission_id, crew_id));
INSERT INTO ships VALUES
 (1,'Orion','cruiser',12,2018),(2,'Vega','scout',4,2021),(3,'Lyra','cargo',8,2015),
 (4,'Nova','scout',3,2023),(5,'Atlas','cargo',10,NULL);
INSERT INTO crew VALUES
 (1,'Ada','captain',9500,1,NULL,'2018-03-01'),(2,'Boris','engineer',6200,1,1,'2019-07-15'),
 (3,'Chen','pilot',7100,1,1,'2020-01-10'),(4,'Dina','captain',8800,2,NULL,'2021-02-20'),
 (5,'Egor','pilot',6900,2,4,'2021-05-05'),(6,'Fatima','engineer',6400,3,8,'2016-11-30'),
 (7,'Gleb','medic',5900,1,1,'2022-08-01'),(8,'Hana','captain',8600,3,NULL,'2015-09-12'),
 (9,'Ivan','pilot',7100,3,8,'2023-04-18'),(10,'Jun','engineer',6200,NULL,NULL,'2024-06-03');
INSERT INTO planets VALUES
 (1,'Mars',225.0,0),(2,'Europa',628.0,0),(3,'Kepler-22b',5870000.0,1),(4,'Titan',1200.0,0),(5,'Proxima b',40100.0,1);
INSERT INTO missions VALUES
 (1,'Ice drill',1,2,'done','2024-01-15',1200),(2,'Red supply',3,1,'done','2024-02-10',450),
 (3,'Deep look',2,5,'active','2024-05-01',3100),(4,'Methane lake',1,4,'failed','2024-06-20',900),
 (5,'Second base',3,1,'active','2024-09-05',700),(6,'New home',1,3,'planned','2025-01-10',NULL);
INSERT INTO mission_crew VALUES
 (1,1,120),(1,2,200),(1,3,150),(2,6,80),(2,8,60),(3,4,310),(3,5,290),(4,1,40),(4,3,55),(4,7,70),(5,8,90),(5,9,110);
`
