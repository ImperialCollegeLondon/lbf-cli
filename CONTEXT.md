# lbf

Lands datasets in the lab's Azure storage and retrieves them, recording where each one came from and which rules it meets.

## Language

### Datasets

**Dataset**:
A set of files landed together under one Dataset ID, never changed after landing.
_Avoid_: upload, payload, run

**Dataset ID**:
The name lbf gives a dataset when it is published: date, two words and four hex digits, e.g. `20261001-fancy-dassie-eadb`.
_Avoid_: target ID, run ID

**Layer**:
How refined a dataset is: **bronze** holds data as it arrived from an instrument, **silver** holds data derived from bronze. Each layer is a container in the storage account.
_Avoid_: grade, tier, stage

**Storage account**:
The Azure account holding every layer, found by its tag (production `tag=storage`, test `tag=storage-test`).

### Describing a dataset

**Provenance**:
What a publisher states about how a dataset was produced: its parent, the instruments, and its properties.
_Avoid_: metadata, lineage

**Parent**:
The dataset another was derived from (`derived_from`). A dataset has at most one.
_Avoid_: source, target

**Instrument**:
A versioned piece of software that produced a derived dataset, e.g. CellProfiler 4.2.6 or a pipeline.
_Avoid_: tool, workflow

**Property**:
A named value describing a dataset, e.g. `sample_id` or `wavelength_nm`: text, a number or true/false, as its profile types it. A profile declares a property with a rule for it; the crate then holds it as a term of its own. Some names are reserved for lbf, and a declared property cannot take a name RO-Crate defines.
_Avoid_: tag, metadata field

**Profile**:
A named, versioned set of rules a dataset's crate must meet before it is published, written as a MASP profile crate. Its rules are classes of entity and the properties each must have; a class of files can also say which JSON Schema what they hold must meet. A rule on the dataset for a term lbf does not write itself declares a property. Identified by a URI naming its name and version, which the crate records, and the dataset keeps the profile itself. Profiles build on one another, and every dataset meets the bronze profile as well as its own.
_Avoid_: schema, shape, contract

**MASP**:
RO-Crate Machine Actionable Schemas and Profiles, the community format a profile is written in, which RO-Crate editors also read.

**Crate**:
The RO-Crate record published beside a dataset's files: its ID, parent, instruments, properties, files and profiles.
_Avoid_: sidecar, manifest

### Actions

**Publish**:
Validate a folder against a profile and land it as a new dataset.
_Avoid_: upload, ingest

**Fetch**:
Retrieve a dataset by its ID.
_Avoid_: download, pull
