package tenantmove

// Class says how a table travels (sprint 8.3, section 5.5).
type Class string

// The classes of the inventory.
const (
	ClassRecord     Class = "record"     // moved as it is; equal at release
	ClassState      Class = "state"      // moved; may change at the source after the export
	ClassDependency Class = "dependency" // platform rows the tenant's rows point at
	ClassRebuilt    Class = "rebuilt"    // derived: rebuilt at the destination, not in the bundle
	ClassExcluded   Class = "excluded"   // stays with the cell
)

// Table is one row of the inventory. Every statement is a string constant: no statement is built from a
// table name, a column name or a value at run time, and the tenant reaches a statement through
// the cell's tenant setting of the transaction or a bound parameter.
type Table struct {
	Name   string
	Class  Class
	Export string // COPY (SELECT ...) TO STDOUT
	Import string // COPY pandokos.<t> FROM STDIN
	Delete string // DELETE ... WHERE <tenant filter>, used by release
	Count  string // SELECT count(*) ..., the zero count of release
}

// Inventory lists the tables of section 5.5 in import order. Empty until the sprint fills it.
var Inventory = []Table{}
