CREATE TABLE users (
 id bigserial PRIMARY KEY, username varchar(254) NOT NULL UNIQUE,
 password text NOT NULL, full_name varchar(120) NOT NULL, phone_number varchar(16) NOT NULL,
 role text NOT NULL DEFAULT 'ROLE_USER' CHECK (role IN ('ROLE_USER','ROLE_ADMIN'))
);
CREATE TABLE categories (
 id bigserial PRIMARY KEY, name varchar(80) NOT NULL, type text NOT NULL CHECK (type IN ('INCOME','EXPENSE')),
 user_id bigint REFERENCES users(id),
 UNIQUE(id,type)
);
CREATE UNIQUE INDEX categories_default_name ON categories(lower(name)) WHERE user_id IS NULL;
CREATE UNIQUE INDEX categories_owner_name ON categories(user_id,lower(name)) WHERE user_id IS NOT NULL;
CREATE TABLE transactions (
 id bigserial PRIMARY KEY, user_id bigint NOT NULL REFERENCES users(id), category_id bigint NOT NULL,
 type text NOT NULL CHECK (type IN ('INCOME','EXPENSE')), amount numeric(18,2) NOT NULL CHECK (amount>0),
 date date NOT NULL, description varchar(500) NOT NULL DEFAULT '',
 FOREIGN KEY(category_id,type) REFERENCES categories(id,type)
);
CREATE INDEX transactions_owner_date ON transactions(user_id,date DESC,id DESC);
CREATE INDEX transactions_owner_category_date ON transactions(user_id,category_id,date DESC,id DESC);
CREATE INDEX transactions_income_report ON transactions(user_id,date) INCLUDE(amount,category_id) WHERE type='INCOME';
CREATE INDEX transactions_expense_report ON transactions(user_id,date) INCLUDE(amount,category_id) WHERE type='EXPENSE';
CREATE TABLE goals (
 id bigserial PRIMARY KEY, user_id bigint NOT NULL REFERENCES users(id), goal_name varchar(120) NOT NULL,
 target_amount numeric(18,2) NOT NULL CHECK(target_amount>0), start_date date NOT NULL DEFAULT CURRENT_DATE,
 target_date date NOT NULL CHECK(target_date>=start_date)
);
CREATE INDEX goals_owner ON goals(user_id,id);
INSERT INTO categories(name,type) VALUES ('Salary','INCOME'),('Other Income','INCOME'),('Food','EXPENSE'),('Rent','EXPENSE'),('Travel','EXPENSE'),('Other Expense','EXPENSE');
