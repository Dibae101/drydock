using Npgsql;
using Warehouse.Core;

var builder = WebApplication.CreateBuilder(args);
var release = Environment.GetEnvironmentVariable("RELEASE_ID") ?? "local";
var connection = new NpgsqlConnectionStringBuilder {
    Host = Environment.GetEnvironmentVariable("PGHOST") ?? "postgres",
    Database = "warehouse", Username = "warehouse",
    Password = Environment.GetEnvironmentVariable("PGPASSWORD") ?? throw new InvalidOperationException("Missing database binding"),
    MaxPoolSize = 8, Timeout = 4
};
builder.Services.AddSingleton(NpgsqlDataSource.Create(connection.ConnectionString));
builder.Services.AddHostedService<DispatchWorker>();
var app = builder.Build();
app.Urls.Add("http://0.0.0.0:8127");
var db = app.Services.GetRequiredService<NpgsqlDataSource>();
await using (var init = db.CreateCommand("""
    CREATE TABLE IF NOT EXISTS stock (sku text PRIMARY KEY, units integer NOT NULL CHECK (units >= 0));
    INSERT INTO stock VALUES ('PUMP-7', 100) ON CONFLICT DO NOTHING;
    CREATE TABLE IF NOT EXISTS reservations (
        id uuid PRIMARY KEY, sku text NOT NULL, units integer NOT NULL CHECK (units > 0), dispatched boolean NOT NULL DEFAULT false
    );
    """)) await init.ExecuteNonQueryAsync();

app.MapGet("/ready", async (CancellationToken ct) => {
    if (Environment.GetEnvironmentVariable("REJECT_CANDIDATE") == "true")
        return Results.StatusCode(503);
    await using var check = db.CreateCommand("SELECT 1 FROM stock WHERE sku = 'PUMP-7'");
    return await check.ExecuteScalarAsync(ct) is int ? Results.Ok(new { release, database = "ready" }) : Results.StatusCode(503);
});

app.MapGet("/inventory/{sku}", async (string sku, CancellationToken ct) => {
    await using var cmd = db.CreateCommand("SELECT units FROM stock WHERE sku = $1");
    cmd.Parameters.AddWithValue(sku);
    return await cmd.ExecuteScalarAsync(ct) is int units ? Results.Ok(new { sku, units, release }) : Results.NotFound();
});

app.MapPost("/reservations", async (Reservation r, CancellationToken ct) => {
    if (!r.Valid) return Results.BadRequest();
    await using var conn = await db.OpenConnectionAsync(ct);
    await using var tx = await conn.BeginTransactionAsync(ct);
    await using var insert = new NpgsqlCommand("INSERT INTO reservations(id,sku,units) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING",conn,tx);
    insert.Parameters.AddWithValue(r.RequestId);
    insert.Parameters.AddWithValue(r.Sku);
    insert.Parameters.AddWithValue(r.Quantity);
    if (await insert.ExecuteNonQueryAsync(ct) == 0) {
        await using var previous = new NpgsqlCommand("SELECT sku, units FROM reservations WHERE id=$1",conn,tx);
        previous.Parameters.AddWithValue(r.RequestId);
        await using var row = await previous.ExecuteReaderAsync(ct);
        if (!await row.ReadAsync(ct) || !r.Matches(row.GetString(0),row.GetInt32(1))) return Results.Conflict();
        return Results.Ok(new { duplicate = true });
    }
    await using var debit = new NpgsqlCommand("UPDATE stock SET units=units-$1 WHERE sku=$2 AND units >= $1",conn,tx);
    debit.Parameters.AddWithValue(r.Quantity);
    debit.Parameters.AddWithValue(r.Sku);
    if (await debit.ExecuteNonQueryAsync(ct) != 1) return Results.Conflict();
    await tx.CommitAsync(ct);
    return Results.Created("/reservations/"+r.RequestId,new { duplicate = false, r.RequestId });
});

app.MapGet("/metrics", async (CancellationToken ct) => {
    await using var cmd = db.CreateCommand("SELECT count(*), count(*) FILTER (WHERE dispatched) FROM reservations");
    await using var result = await cmd.ExecuteReaderAsync(ct);
    await result.ReadAsync(ct);
    var metrics = $"warehouse_reservations {result.GetInt64(0)}\nwarehouse_dispatched {result.GetInt64(1)}\n";
    return Results.Text(metrics, "text/plain; version=0.0.4; charset=utf-8");
});
await app.RunAsync();

sealed class DispatchWorker(NpgsqlDataSource db, ILogger<DispatchWorker> logger) : BackgroundService
{
    protected override async Task ExecuteAsync(CancellationToken ct) {
        using var tick = new PeriodicTimer(TimeSpan.FromSeconds(2));
        while (await tick.WaitForNextTickAsync(ct)) {
            await using var cmd = db.CreateCommand("UPDATE reservations SET dispatched=true WHERE NOT dispatched");
            var count = await cmd.ExecuteNonQueryAsync(ct);
            if(count > 0) logger.LogInformation("Dispatched {Count} reservations",count);
        }
    }
}
