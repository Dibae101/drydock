namespace Warehouse.Core;

public sealed record Reservation(Guid RequestId, string Sku, int Quantity)
{
    public bool Valid => RequestId != Guid.Empty
        && Sku is { Length: >= 3 and <= 32 } && Sku.All(c => char.IsAsciiLetterOrDigit(c) || c == '-')
        && Quantity is >= 1 and <= 1000;

    public bool Matches(string sku, int quantity) => Sku == sku && Quantity == quantity;
}
