<a id="面向脑电时序数据的自适应压缩与分层索引查询eegdb-的设计与初步评估"></a>

# 面向脑电时序数据的自适应压缩与分层索引查询：EEGDB 的设计与初步评估 / Self-adaptation compression and stratification indexing for brain time series data: design and preliminary assessment of EEGDB

> 论文草稿，2026 年 11 月。本文的实现描述以本工作区 `eegdb-codec` 与 `eegdb-storage` 为准；实验结果引用仓库现有记录，尚非多数据集、同条件的正式性能评测。<br>Draft dissertation, November 2026. This work is described in terms of `eegdb-codec` and `eegdb-storage` for this working area; the results of the experiment refer to existing warehouse records which are not yet a formal performance assessment of multiple data sets and conditions.

<a id="摘要"></a>

## 摘要 / Summary

长时程、多通道脑电记录同时要求降低存储成本、保持波形可复原，并支持按通道和时间区间快速读取。单一压缩算法通常只优化码率或计算成本，完整文件解压又会增加短区间查询的开销。本文分析 EEGDB 的联合设计：编码端对每个数据块选择信号预测、位打包、Rice 编码、通用块压缩及可选多通道编码；存储端将压缩载荷写入带块索引、通道索引和范围过滤信息的 EDB 文件；读取端按采样索引定位相交块，再按通道解码相关载荷。部分编码格式进一步提供帧级范围解码。已有一份 23 通道、约 513 MB 的 PSG 文件实验显示，`best` 模式生成的 EDB 为 155.97 MB（源文件的 30.39%），但导入约需 6 分 15 秒；`zstd` 模式为 173.54 MB，导入约 60 秒。该结果证明实现可在此数据上取得压缩与速度的不同权衡，尚不能证明优于所有既有 EEG 压缩方法。EEGDB 的主要系统优势是压缩策略与可查询布局协同设计，而非某一个编码器在所有信号上都达到最高压缩率。

Long-range, multi-channel brain-electric records require lower storage costs, wave-shaped recovery, and support rapid reading by channel and time. A single compression algorithm usually only optimizes code rates or calculates costs, and full file decompression increases the cost of short-range queries. EEGDB Joint Design: Encoding End selects signal predictions, bitpackages, Rice coding, common block compression and optional multi-channel coding for each data block; Storage-ends write compressed loads into EDB files with block index, channel index and range filtering information; Read-end interlocks the section by sample indexing, and then decode the relevant payload by channel. Part-coding format provides further frame range decodes. A PSG file experiment with 23 channels, about 513 MB shows, `best` The mode-generated EDB is 155.97 MB (30.39% of the source file), but import takes approximately 6 minutes 15 seconds; `zstd` The mode is 17354 MB, importing about 60 seconds. The result proves that a different trade-off between compression and speed can be achieved on this data and does not yet prove to be better than all existing EEG compression methods. EEGDB The main system advantage is that the compression strategy is designed in conjunction with a searchable layout, rather than having a single encoder achieves a maximum compression rate on all signals.

**关键词：** 脑电；无损压缩；自适应编码；时序索引；范围查询；EDB

**Keywords:** Brain; no loss compression; self-adaptation code; time series index; scope query; EDB

<a id="1-引言"></a>

## 1 引言 / Introduction

EDF/EDF+ 是生理信号交换格式，规定了记录及数据记录的组织方式[1]。长时程 EEG 的存储与读取需求则超出单纯文件交换：研究人员常只查看某一通道的数秒波形，而归档系统需保存完整记录。现有研究涉及预测与熵编码、多通道相关性、变换量化及近无损压缩[2–5]。其压缩比与重建质量必须和读取粒度、编码耗时一起评价。

EDF/EDF+ is a physiological signal exchange format that sets out how records and data records are organized [1]. The storage and reading needs of EEG over a long time range are more than simply document exchange: researchers often look at only a few-second waveform of a particular channel, and the archiving system needs to keep a complete record. The available research involves predictions and entropy coding, multi-channel correlations, transformation quantification, and near-neutral compression [2-5]. Its compression ratio must be evaluated in conjunction with the quality of the reconstruction and the volume of the particles and the time taken to read the code.

本文的贡献是对 EEGDB 当前实现作可核查的系统描述，并建立与已有方法的公平比较框架。具体包括：（1）按块自适应压缩及无损/有损策略边界；（2）EDB 中按文件、块、通道、帧逐级缩小解码范围的机制；（3）基于已有实验的初步证据和待完成的对照实验。

This contribution is a verifiable system description of EEGDB, which is currently being achieved, and a framework for fair comparison with existing methods. These include: (1) self-adaptation by block and no/destructive strategic boundaries; (2) mechanisms in EDB to downscale decode by document, block, channel, frame; and (3) preliminary evidence based on available experiments and comparative experiments to be completed.

<a id="2-相关工作与比较维度"></a>

## 2 相关工作与比较维度 / 2. Related work and comparative dimensions

EEG 无损压缩通常利用时间预测残差，再用 Huffman、算术或其他熵编码降低码率；多通道方法还可利用空间相关性。Shaw 等比较了单通道与多通道的多种无损预测和编码方法[2]。Antoniol 与 Tonella 研究了上下文建模、通用压缩器及预测编码[3]。这些工作说明预测器和通道关联会影响码率，但其论文指标不能直接代替 EDB 的端到端区间查询指标。

EEG no-lose compression usually uses time predictions to reduce coding rates using Huffman, arithmetic or other entropy codes; space relevance can also be used in multi-channel methods. Shaw compares multiple non-lost prediction and coding methods for single- and multi-channels [2]. Antoniol and Tonella study context modelling, universal compressors, and predictive coding[3]. These efforts indicate the impact code ratio of the predictor and channel linkages, but their paper indicators cannot directly replace EDB ' s end-to-end-to-end query indicators.

有损路径常通过小波或其他变换及量化换取更高压缩率，必须同时报告频谱、波形和临床任务指标。小波系数量化研究发现，不同量化方式对功率谱的影响不同[4]；JPEG2000 EEG 压缩研究以癫痫检测性能检验失真影响[5]。因此，EEGDB 的无损模式应与无损基线比较，有损模式应在相同误差约束下另行比较。

Damages to pathways often occur in exchange for higher compression rates through small waves or other transformations and quantifications. Spectrum, waveform and clinical mission indicators must be reported at the same time. EEGDB The no-lose model should be compared with the no-loss baseline and the impairment model should be compared separately under the same margin of error.

| 方法类别<br>Type of methodology | 典型机制<br>Typical mechanisms | 主要评价指标<br>Key evaluation indicators | 与 EEGDB 的关系<br>Relationship to EEGDB |
|---|---|---|---|
| 预测与熵编码<br>Projection and entropy encoding | 时间预测、残差编码<br>Time projection, disability code | bits/sample、编码和解码吞吐<br>Bits/sample, coding and code stale | EEGDB 包含 Delta/BitPack、Rice、LPC-Rice 等候选；应在相同数据上实测<br>EEGDB includes candidates such as Delta/BitPack, Rice, LPC-Rice; should be measured on the same data |
| 多通道编码<br>Multichannel Encoding | 通道间参考或联合模型<br>Inter-channel reference or joint model | 码率、依赖通道的解码成本<br>Code rate, decode cost of relying on channel | EEGDB 提供 MultiChannel Rice、Graph Rice 和 FLAC bundle；范围查询可能增加父通道重建成本<br>EEGDB provides Multichannel Rice, Graph Rice and FLAC roundle; scope queries may increase the cost of re-establishing parent channels |
| 变换有损压缩<br>Change impaired compression. | DWT、DCT、量化<br>DWT, DCT, quantification | 压缩率、RMSE、频谱误差、任务性能<br>Compression rate, RMSE, spectrum error, mission performance | EEGDB 有可选有损路径，不能与无损结果混排<br>EEGDB has an optional path to damage and cannot be mixed with a no-lost result |
| 通用文件压缩<br>Generic file compression | gzip、zstd 等整文件压缩<br>gzip, zstd etc. compression of whole files | 文件大小、全文件吞吐<br>File Size, Full File Spaming | EDB 的块索引使短区间查询无需解压所有块；仍需实测实际延迟<br>EDB block index does not have to depress all blocks for short-range queries; actual delay is still measured |

<a id="3-eegdb-的压缩与存储设计"></a>

## 3 EEGDB 的压缩与存储设计 / Compression and storage design for 3 EEGDB

<a id="31-数据块自适应压缩"></a>

### 3.1 数据块自适应压缩 / 3.1 Data block self-adapted compression

`eegdb-codec` 对整数波形支持 Delta+BitPack、预测残差 Rice、LPC-Rice、AdaptivePCM、FLAC/WavPack 等路径，对浮点波形支持 Gorilla XOR 与可逆仿射整数化。部分信号编码载荷可再使用 LZ4 或 Zstd。编码结果保存算法标识，解码器依标识路由。`fast`、`balanced`、`smallest` 策略分别改变候选范围和成本权衡；稳定数据块可复用历史选择，信号画像变化时重新规划。多通道候选在编码收益足够时才选用。以上是实现策略，并不保证每块都获得全局最优码长。

`eegdb-codec` Supports integer wave-shaped paths such as Delta+BitPack, predicted disability Rice, LPC-Rice, AdaptivePCM, FLAC/WavPack, and Gorilla XOR and reversible integerization of floating-spot waves. Some signal coding loads can be used again with LZ4 or Zstd. The coding results preserve algorithms and decodifiers by which they are marked. The `fast`, `balanced` and `smallest` strategies change the range and cost balance; stabilization data blocks can be reused for historical selection, reprogrammed when a signature image changes. Multi-channel candidates are selected only if the coding benefits are sufficient.

显式启用的共享 Huffman 路径使用自带模型与帧目录的 SHF1，或在 EDB 的扩展元数据中存储模型并由 SHR1 引用。其帧目录支持只重建与查询相交的帧。该路径目前是 EDF 导入的可选功能，默认压缩流程不自动启用；部分旧版读取器也不支持 SHR1。

The visible-enabled shared Huffman path uses the SHF1 of a home-banded model and frame directory, or it is stored in an EDB extended metadata file and referenced by SHR1. Its frame directory supports only recreates frames that intersect with queries. This path is currently optional for EDF imports and the default compression process is not automatically enabled; some old versions of readers do not support SHR1.

<a id="32-edb-文件及范围查询"></a>

### 3.2 EDB 文件及范围查询 / 3.2 EDB Documentation and Scope Query

数据库目录使用 SQLite 保存记录、通道和 SSTable 引用，WAL 与 MemTable 接纳尚未落盘的写入；不可变 `.edb` 文件保存头部、通道目录、数据块、块索引和通道索引。块索引记录采样范围、文件偏移及块长度；通道索引记录通道的覆盖范围。读取给定半开区间 `[s,e)` 时，查询引擎先按 SSTable 引用的采样范围排除不相交文件；EDB Reader 检查通道是否存在，根据块最大采样索引用二分法找起始块，再遍历与区间相交的块。Reader 另提供通道覆盖与 Bloom 过滤接口，但当前主查询路径未调用该过滤接口。块内读取检查完整性，扫描 chunk 头，仅将目标通道对应载荷交给 codec，并裁剪到请求区间。若采用支持范围解码的编码格式，进一步只重建相交的分区或帧。

Database directories use SQLite for record-keeping, channel and stable references, and WAL and MemTable for undefeated writings; `.edb` files are not subject to change. A block index records sampling ranges, file deviations and block lengths; a channel index channel coverage. When reading to a semi-open area `[s,e)`, the query engine first excludes non-transaction files from the sample range quoted in SSTable; EDB Reader checks the existence of channels, searching for opening blocks under the maximum block sample index, cross-sections. Reader also provides channel cover with Bloom filtering, but the current main query path does not use that filter interface. Read the integrity of the block, scan chunk headers, only handing them over to codec and cropping between requests.

该查询路径的块定位成本约为 `O(log B + K)`，其中 `B` 是文件中的块数，`K` 是扫描的相交块数；实际时间还包括文件筛选、块校验、chunk 扫描和所选算法的解码成本。块内目前顺序查找目标通道 chunk，并非通道级随机偏移索引。Gorilla 和 DWT/DCT 的现有范围 API 可能先解完整通道载荷再切片；Graph Rice 可能重建依赖的父通道。因此“范围查询”不等于所有编码器都能以同样低的解码成本读取单秒波形。

The block locator cost of this query path is about `O(log B + K)`, where `B` is the number of blocks in a file and `K` is the number of scanned intersections; the actual time also includes the cost of decoded files filtering, block checking, chunk scans and selected algorithms. The current sequence within the block looks for the target channel cunk, which is not a random deviation index at the level. Gorilla and DWT/DCT API may solve the complete link load before slices are cut; Graph Rice may recreate the dependent parent channel. So " Scope queries" does not mean that all encoders can read a single-second wave at the same low code cost.

<a id="33-联合设计的收益与代价"></a>

### 3.3 联合设计的收益与代价 / 3.3 Gains and costs of joint design

按块编码允许局部信号特征变化时切换算法，保留无损精确重建路径；分层索引避免为短区间读取扫描整个记录；帧目录可继续缩小部分编码格式的重建范围。代价是每块头部和索引占空间，`smallest`/`best` 的候选试算提高导入耗时，多通道编码可能增加单通道读取成本。压缩比、导入速度和查询延迟应作为三维目标联合报告。

Block-coding allows local signature characteristics to change by cutting conversion method and keeping the path for reconstruction without loss; a layered index avoids reading the entire record in short slots; a frame directory can continue to reduce the redevelopment of the partial coding format. The cost is that each block has space on its head and index, `smallest`/`best` ' s candidate trial increase in import time, and multi-channel encoding may increase the cost of single channel reading. Compression ratio, import speed and query delay should be reported as a three-dimensional joint goal.

<a id="4-初步实验与结果"></a>

## 4 初步实验与结果 / 4 Preliminary experiments and results

仓库记录的一次固定输入实验使用约 513.32 MB、23 通道 PSG EDF/BDF 文件，10 秒导入块。结果如下。`EDB/source` 是最终 EDB 文件字节数除以输入文件字节数；`payload/raw` 则是压缩采样载荷除以声明的原始采样字节数，两个分母不同，不宜混用。

A fixed input experiment recorded in the warehouse uses approximately 513.32 MB, 23 channel PSG EDF/BDF files, import blocks in 10 seconds. The result is as follows. `EDB/source` is the final EDB file byte divided by the input byte; `payload/raw` is the compressed sample load divided by the declared original sample bytes, which are not suitable for mixing.

| 模式<br>Mode | EDB 大小<br>EDB Size | EDB/source | payload/raw | 导入时间<br>Import Time |
|---|---:|---:|---:|---:|
| best | 155.97 MB | 30.39% | 30.10% | 约 6 分 15 秒<br>About 6 minutes 15 seconds |
| zstd | 173.54 MB | 33.81% | 33.55% | 60.15 秒<br>60.15 seconds |
| flac | 178.91 MB | 34.85% | 34.61% | 67.15 秒<br>67.15 seconds |
| lz4 | 183.66 MB | 35.78% | 35.54% | 38.55 秒<br>38.55 seconds |
| wavpack | 239.85 MB | 46.72% | 46.58% | 61.82 秒<br>61.82 seconds |

在该文件上，`best` 比 `zstd` 少 17.57 MB，但导入约慢 6.2 倍。`best` 的实际 chunk 使用 Rice、Zstd、FrameBitPack、FLAC、LZ4 和 Delta，支持“局部选择确实发生”的结论。另一个可选共享 Huffman 实验在单个 S001 记录上使 SSTable 从 24,846,542 字节降至 15,218,641 字节，并验证了 64 通道样本相等；其他四个 INT24 记录未获收益，仍选择原有编码。这些实验均来自仓库既有记录，数据集规模与硬件控制不足以支持跨论文性能排名。

In this document, `best` is 17.57 MB less than `zstd`, but imports are about 6.2 times slower. The actual chunk of `best` uses Rice, Zstd, FrameBitpack, FLAC, LZ4 and Delta to support the conclusion that “local selections do occur”. Another option, shared Huffman, in a single S001 record, reduces STtable from 24,846,542 bytes to 15,218,641 bytes and validates 64 channel samples; four other INT24 records do not yield any returns, still choosing their original code. These experiments come from warehouse records, dataset size and hardware controls are insufficient to support cross-thesis performance rankings.

<a id="5-eegdb-的优势限制与后续验证"></a>

## 5 EEGDB 的优势、限制与后续验证 / 5 Advantages, limitations and follow-up verification of EEGDB

**已由实现支持的优势：**（1）同一文件可按块选不同无损编码；（2）SSTable 范围过滤和 EDB 块索引能缩小需要处理的数据范围；（3）部分 codec 具有分区或帧级范围解码；（4）可在压缩率与导入耗时之间选择策略；（5）完整性校验和可逆编码路径有利于保留原始波形。

**has the advantage of achieving support:** (1) can select a non-destructive code by block; (2) SSTable range filter and EDB block index can reduce the amount of data to be processed; (3) part codec has a partition or frame range decoded; (4) policy can be selected between compression rate and import time-consuming; (5) completeness calibration and reversible encodering paths can help retain original wave shapes.

**目前不能宣称的优势：** EEGDB 尚无公开的多数据集、同硬件、同数据类型、同误差约束的实验来证明其压缩率、查询延迟或临床效果全面优于既有方法。EDF 是交换格式，压缩论文多只报告码率，直接用单个 EDB/EDF 大小与文献数字比较不公平。共享模型、bundle 与有损模式的优势也依赖数据分布。

**Current undeclared advantages:** EEGDB There is no publicly available multi-data set, hardware, data type, and error-bound experiments to prove that the compression rate, query delay, or clinical effects are fully better than the established methods. EDF is a swap format that compresses the number of papers with a report code rate, and it is unfair to compare the number of documents directly with the individual EDB/EDF size. Sharing models, bookle and the advantages of damaging patterns also depend on data distribution.

正式评测应纳入多个公开 EEG 数据集，记录通道数、采样率、原始位宽、记录时长及噪声/伪迹比例。基线至少包括原始 EDF、整文件 zstd、FLAC/WavPack、固定 Delta/Rice，以及可复现的多通道预测方法。分别测最终文件大小、bits/sample、编码与全量解码吞吐、1 秒/10 秒单通道与多通道查询的 P50/P95 延迟、峰值内存和无损逐样本一致性。有损比较另设相同误差预算，并报告 RMSE、SNR、频段功率差异及下游任务表现。只有在上述对照完成后，才能量化 EEGDB 相对现有方案的综合优势。

The baseline includes at least the original EDF, whole file zstd, FLAC/WavPack, fixed Delta/Rice, and reversible multi-channel prediction methods. The final file size, bits/sample, code and full-scale decoded throughput, 1 second/10 single channel and P50/P95 delay, peak in-time and no-lose sample consistency for multi-channel queries. EEGDB Integrated advantages relative to existing programmes.

<a id="6-结论"></a>

## 6 结论 / Conclusion

EEGDB 将自适应压缩与 EDB 分层索引组合起来，面向“长期归档、局部读取”的 EEG 使用模式。当前单文件实验显示显著的空间节省及可调的编码时间；代码路径支持按块定位和部分编码格式的局部解码。最稳妥的结论是：EEGDB 提供了可压缩、可索引、可按区间读取的系统架构，其相对现有 EEG 压缩算法的定量优势仍需公平基准验证。

EEGDB combines self-adaptation compression with EDB stratification index, and addresses the EEG use mode for “long-term archiving, local reading”. Current single file experiments show significant space savings and modifiable coding times; code paths support local decoders in block positioning and partial encoding formats. The most conservative conclusion is that EEGDB provides a system architecture that can be compressed, indexable, readable from region to area, and whose quantitative advantages relative to existing EEG compression algorithms still require fair benchmarking.

<a id="参考文献与实现依据"></a>

## 参考文献与实现依据 / References and basis for achievement

[1] [EDF+ specification](https://www.edfplus.info/specs/edfplus.html).

[2] [Shaw et al., *Highly Efficient Compression Algorithms for Multichannel EEG*](https://pubmed.ncbi.nlm.nih.gov/29752230/), 2018.

[3] [Antoniol and Tonella, *Context-based lossless and near-lossless compression of EEG signals*](https://pubmed.ncbi.nlm.nih.gov/10719487/).

[4] [*An Evaluation of the Effects of Wavelet Coefficient Quantization in Transform Based EEG Compression*](https://pmc.ncbi.nlm.nih.gov/articles/PMC4754580/).

[5] [*EEG compression using JPEG2000: how much loss is too much?*](https://pubmed.ncbi.nlm.nih.gov/21097193/).

实现依据：`eegdb-codec/docs/ARCHITECTURE.md`、`eegdb-codec/docs/BENCHMARK.md`、`eegdb-codec/docs/SHARED_HUFFMAN.md`、`eegdb-storage/internal/sstable/{layout,reader,writer}.go`、`eegdb-storage/docs/EDF_COMPRESSION_BENCHMARK.md`、`eegdb-storage/docs/SHARED_HUFFMAN.md`。参考文献 [1–5] 用于说明既有研究，EEGDB 数值仅取自本仓库记录。

Basis of achievement: `eegdb-codec/docs/ARCHITECTURE.md` 、 `eegdb-codec/docs/BENCHMARK.md` 、 `eegdb-codec/docs/SHARED_HUFFMAN.md` 、 `eegdb-storage/internal/sstable/{layout,reader,writer}.go` 、 `eegdb-storage/docs/EDF_COMPRESSION_BENCHMARK.md` 、 `eegdb-storage/docs/SHARED_HUFFMAN.md` . References [1-5] are used to describe existing research, EEGDB Values are taken from this repository only.
