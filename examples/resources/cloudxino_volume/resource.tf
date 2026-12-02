# A 50 GB disk for the database. Changing server_id moves it; removing it detaches it (the data stays).
resource "cloudxino_volume" "db_data" {
  name      = "db-data"
  size_gb   = 50
  server_id = cloudxino_server.db.id
}

output "db_data_device" {
  value = cloudxino_volume.db_data.device # format and mount it inside the server
}
