package storage

// NewS3StorageWithTransport exposes newS3Storage to package storage_test so
// integration tests can observe the HTTP requests a delete issues.
var NewS3StorageWithTransport = newS3Storage
