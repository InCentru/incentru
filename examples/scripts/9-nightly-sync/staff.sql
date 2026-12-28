CREATE TABLE staff (
    uid VARCHAR(80) PRIMARY KEY,
    given_name VARCHAR(80) NOT NULL,
    surname VARCHAR(80) NOT NULL,
    title VARCHAR(120) NOT NULL
);

INSERT INTO staff (uid, given_name, surname, title) VALUES
    ('priya.nair', 'Priya', 'Nair', 'Head of Sales'),
    ('amara.okafor', 'Amara', 'Okafor', 'Sales Lead'),
    ('felix.novak', 'Felix', 'Novak', 'Account Executive'),
    ('ida.larsen', 'Ida', 'Larsen', 'Sales Assistant');
