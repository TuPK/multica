CREATE TABLE customers (
  id bigint PRIMARY KEY,
  name varchar(120) NOT NULL,
  email varchar(200),
  phone varchar(20)
);

CREATE TABLE orders (
  id bigint PRIMARY KEY,
  code varchar(20) NOT NULL UNIQUE,
  customer_id bigint NOT NULL,
  total varchar(30) NOT NULL,
  status varchar(20) NOT NULL,
  created_at timestamp NOT NULL
);

CREATE TABLE users (
  id bigint PRIMARY KEY,
  username varchar(60) NOT NULL UNIQUE,
  role varchar(20) NOT NULL
);
