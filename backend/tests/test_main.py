from app.main import parse_allowed_origins


def test_parse_allowed_origins_defaults_to_local_frontend_when_unset():
    assert parse_allowed_origins(None) == ["http://localhost:3000"]


def test_parse_allowed_origins_defaults_when_blank():
    assert parse_allowed_origins("  , ") == ["http://localhost:3000"]


def test_parse_allowed_origins_splits_and_trims_comma_list():
    raw = "https://ask.example.com, http://localhost:3000 "
    assert parse_allowed_origins(raw) == ["https://ask.example.com", "http://localhost:3000"]
