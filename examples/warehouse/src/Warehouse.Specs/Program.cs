using Warehouse.Core;
var sample = new Reservation(Guid.NewGuid(), "PUMP-7", 4);
bool[] specs = [
    sample.Valid, !(sample with { RequestId = Guid.Empty }).Valid,
    !(sample with { Quantity = 0 }).Valid, !(sample with { Quantity = 1001 }).Valid,
    !(sample with { Sku = "../" }).Valid, sample.Matches("PUMP-7", 4),
    !sample.Matches("PUMP-7", 2), !sample.Matches("OTHER", 4)
];
if (specs.Any(passed => !passed)) throw new InvalidOperationException("Reservation rule failed");
Console.WriteLine($"{specs.Length} reservation checks passed");
