// versions:
// 	protoc-gen-go v1.36.11
// 	protoc        v3.20.3
// source: worker/v1/coordinator.proto

package workerv1

import (
	protoreflect "google.golang.org/protobuf/reflect/protoreflect"
	protoimpl "google.golang.org/protobuf/runtime/protoimpl"
	timestamppb "google.golang.org/protobuf/types/known/timestamppb"
	reflect "reflect"
	sync "sync"
	unsafe "unsafe"
)

const (
	// Verify that this generated code is sufficiently up-to-date.
	_ = protoimpl.EnforceVersion(20 - protoimpl.MinVersion)
	// Verify that runtime/protoimpl is sufficiently up-to-date.
	_ = protoimpl.EnforceVersion(protoimpl.MaxVersion - 20)
)

type CompletionOutcome int32

const (
	CompletionOutcome_COMPLETION_OUTCOME_UNSPECIFIED CompletionOutcome = 0
	CompletionOutcome_COMPLETION_OUTCOME_SUCCEEDED   CompletionOutcome = 1
	CompletionOutcome_COMPLETION_OUTCOME_FAILED      CompletionOutcome = 2
	CompletionOutcome_COMPLETION_OUTCOME_RETRYABLE   CompletionOutcome = 3
	CompletionOutcome_COMPLETION_OUTCOME_WAIT_TIMER  CompletionOutcome = 4
)

// Enum value maps for CompletionOutcome.
var (
	CompletionOutcome_name = map[int32]string{
		0: "COMPLETION_OUTCOME_UNSPECIFIED",
		1: "COMPLETION_OUTCOME_SUCCEEDED",
		2: "COMPLETION_OUTCOME_FAILED",
		3: "COMPLETION_OUTCOME_RETRYABLE",
		4: "COMPLETION_OUTCOME_WAIT_TIMER",
	}
	CompletionOutcome_value = map[string]int32{
		"COMPLETION_OUTCOME_UNSPECIFIED": 0,
		"COMPLETION_OUTCOME_SUCCEEDED":   1,
		"COMPLETION_OUTCOME_FAILED":      2,
		"COMPLETION_OUTCOME_RETRYABLE":   3,
		"COMPLETION_OUTCOME_WAIT_TIMER":  4,
	}
)

func (x CompletionOutcome) Enum() *CompletionOutcome {
	p := new(CompletionOutcome)
	*p = x
	return p
}

func (x CompletionOutcome) String() string {
	return protoimpl.X.EnumStringOf(x.Descriptor(), protoreflect.EnumNumber(x))
}

func (CompletionOutcome) Descriptor() protoreflect.EnumDescriptor {
	return file_worker_v1_coordinator_proto_enumTypes[0].Descriptor()
}

func (CompletionOutcome) Type() protoreflect.EnumType {
	return &file_worker_v1_coordinator_proto_enumTypes[0]
}

func (x CompletionOutcome) Number() protoreflect.EnumNumber {
	return protoreflect.EnumNumber(x)
}

// Deprecated: Use CompletionOutcome.Descriptor instead.
func (CompletionOutcome) EnumDescriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{0}
}

// The coordinator scopes worker identity to the authenticated tenant.
type RegisterWorkerRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	WorkerId      string                 `protobuf:"bytes,1,opt,name=worker_id,json=workerId,proto3" json:"worker_id,omitempty"`
	Capacity      int32                  `protobuf:"varint,2,opt,name=capacity,proto3" json:"capacity,omitempty"`
	Capabilities  []string               `protobuf:"bytes,3,rep,name=capabilities,proto3" json:"capabilities,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *RegisterWorkerRequest) Reset() {
	*x = RegisterWorkerRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[0]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *RegisterWorkerRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*RegisterWorkerRequest) ProtoMessage() {}

func (x *RegisterWorkerRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[0]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use RegisterWorkerRequest.ProtoReflect.Descriptor instead.
func (*RegisterWorkerRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{0}
}

func (x *RegisterWorkerRequest) GetWorkerId() string {
	if x != nil {
		return x.WorkerId
	}
	return ""
}

func (x *RegisterWorkerRequest) GetCapacity() int32 {
	if x != nil {
		return x.Capacity
	}
	return 0
}

func (x *RegisterWorkerRequest) GetCapabilities() []string {
	if x != nil {
		return x.Capabilities
	}
	return nil
}

type RegisterWorkerResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	WorkerId      string                 `protobuf:"bytes,1,opt,name=worker_id,json=workerId,proto3" json:"worker_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *RegisterWorkerResponse) Reset() {
	*x = RegisterWorkerResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[1]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *RegisterWorkerResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*RegisterWorkerResponse) ProtoMessage() {}

func (x *RegisterWorkerResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[1]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use RegisterWorkerResponse.ProtoReflect.Descriptor instead.
func (*RegisterWorkerResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{1}
}

func (x *RegisterWorkerResponse) GetWorkerId() string {
	if x != nil {
		return x.WorkerId
	}
	return ""
}

type ClaimTaskRequest struct {
	state              protoimpl.MessageState `protogen:"open.v1"`
	WorkerId           string                 `protobuf:"bytes,1,opt,name=worker_id,json=workerId,proto3" json:"worker_id,omitempty"`
	LeaseDurationMs    int64                  `protobuf:"varint,2,opt,name=lease_duration_ms,json=leaseDurationMs,proto3" json:"lease_duration_ms,omitempty"`
	RequiredCapability string                 `protobuf:"bytes,3,opt,name=required_capability,json=requiredCapability,proto3" json:"required_capability,omitempty"`
	unknownFields      protoimpl.UnknownFields
	sizeCache          protoimpl.SizeCache
}

func (x *ClaimTaskRequest) Reset() {
	*x = ClaimTaskRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[2]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClaimTaskRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClaimTaskRequest) ProtoMessage() {}

func (x *ClaimTaskRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[2]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClaimTaskRequest.ProtoReflect.Descriptor instead.
func (*ClaimTaskRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{2}
}

func (x *ClaimTaskRequest) GetWorkerId() string {
	if x != nil {
		return x.WorkerId
	}
	return ""
}

func (x *ClaimTaskRequest) GetLeaseDurationMs() int64 {
	if x != nil {
		return x.LeaseDurationMs
	}
	return 0
}

func (x *ClaimTaskRequest) GetRequiredCapability() string {
	if x != nil {
		return x.RequiredCapability
	}
	return ""
}

// An absent lease means no eligible task was available.
type ClaimTaskResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Lease         *Lease                 `protobuf:"bytes,1,opt,name=lease,proto3" json:"lease,omitempty"`
	Task          *ClaimedTask           `protobuf:"bytes,2,opt,name=task,proto3" json:"task,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ClaimTaskResponse) Reset() {
	*x = ClaimTaskResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[3]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClaimTaskResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClaimTaskResponse) ProtoMessage() {}

func (x *ClaimTaskResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[3]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClaimTaskResponse.ProtoReflect.Descriptor instead.
func (*ClaimTaskResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{3}
}

func (x *ClaimTaskResponse) GetLease() *Lease {
	if x != nil {
		return x.Lease
	}
	return nil
}

func (x *ClaimTaskResponse) GetTask() *ClaimedTask {
	if x != nil {
		return x.Task
	}
	return nil
}

type LeaseHandle struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	TaskId        string                 `protobuf:"bytes,1,opt,name=task_id,json=taskId,proto3" json:"task_id,omitempty"`
	WorkerId      string                 `protobuf:"bytes,2,opt,name=worker_id,json=workerId,proto3" json:"worker_id,omitempty"`
	Attempt       int64                  `protobuf:"varint,3,opt,name=attempt,proto3" json:"attempt,omitempty"`
	Fence         int64                  `protobuf:"varint,4,opt,name=fence,proto3" json:"fence,omitempty"`
	Version       int64                  `protobuf:"varint,5,opt,name=version,proto3" json:"version,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *LeaseHandle) Reset() {
	*x = LeaseHandle{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[4]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *LeaseHandle) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*LeaseHandle) ProtoMessage() {}

func (x *LeaseHandle) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[4]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use LeaseHandle.ProtoReflect.Descriptor instead.
func (*LeaseHandle) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{4}
}

func (x *LeaseHandle) GetTaskId() string {
	if x != nil {
		return x.TaskId
	}
	return ""
}

func (x *LeaseHandle) GetWorkerId() string {
	if x != nil {
		return x.WorkerId
	}
	return ""
}

func (x *LeaseHandle) GetAttempt() int64 {
	if x != nil {
		return x.Attempt
	}
	return 0
}

func (x *LeaseHandle) GetFence() int64 {
	if x != nil {
		return x.Fence
	}
	return 0
}

func (x *LeaseHandle) GetVersion() int64 {
	if x != nil {
		return x.Version
	}
	return 0
}

type Lease struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Handle        *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	ExpiresAt     *timestamppb.Timestamp `protobuf:"bytes,2,opt,name=expires_at,json=expiresAt,proto3" json:"expires_at,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Lease) Reset() {
	*x = Lease{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[5]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Lease) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Lease) ProtoMessage() {}

func (x *Lease) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[5]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Lease.ProtoReflect.Descriptor instead.
func (*Lease) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{5}
}

func (x *Lease) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

func (x *Lease) GetExpiresAt() *timestamppb.Timestamp {
	if x != nil {
		return x.ExpiresAt
	}
	return nil
}

type RenewLeaseRequest struct {
	state           protoimpl.MessageState `protogen:"open.v1"`
	Handle          *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	LeaseDurationMs int64                  `protobuf:"varint,2,opt,name=lease_duration_ms,json=leaseDurationMs,proto3" json:"lease_duration_ms,omitempty"`
	unknownFields   protoimpl.UnknownFields
	sizeCache       protoimpl.SizeCache
}

func (x *RenewLeaseRequest) Reset() {
	*x = RenewLeaseRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[6]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *RenewLeaseRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*RenewLeaseRequest) ProtoMessage() {}

func (x *RenewLeaseRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[6]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use RenewLeaseRequest.ProtoReflect.Descriptor instead.
func (*RenewLeaseRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{6}
}

func (x *RenewLeaseRequest) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

func (x *RenewLeaseRequest) GetLeaseDurationMs() int64 {
	if x != nil {
		return x.LeaseDurationMs
	}
	return 0
}

type RenewLeaseResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Lease         *Lease                 `protobuf:"bytes,1,opt,name=lease,proto3" json:"lease,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *RenewLeaseResponse) Reset() {
	*x = RenewLeaseResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[7]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *RenewLeaseResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*RenewLeaseResponse) ProtoMessage() {}

func (x *RenewLeaseResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[7]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use RenewLeaseResponse.ProtoReflect.Descriptor instead.
func (*RenewLeaseResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{7}
}

func (x *RenewLeaseResponse) GetLease() *Lease {
	if x != nil {
		return x.Lease
	}
	return nil
}

type StartTaskRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Handle        *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *StartTaskRequest) Reset() {
	*x = StartTaskRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[8]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *StartTaskRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*StartTaskRequest) ProtoMessage() {}

func (x *StartTaskRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[8]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use StartTaskRequest.ProtoReflect.Descriptor instead.
func (*StartTaskRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{8}
}

func (x *StartTaskRequest) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

type StartTaskResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Lease         *Lease                 `protobuf:"bytes,1,opt,name=lease,proto3" json:"lease,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *StartTaskResponse) Reset() {
	*x = StartTaskResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[9]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *StartTaskResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*StartTaskResponse) ProtoMessage() {}

func (x *StartTaskResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[9]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use StartTaskResponse.ProtoReflect.Descriptor instead.
func (*StartTaskResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{9}
}

func (x *StartTaskResponse) GetLease() *Lease {
	if x != nil {
		return x.Lease
	}
	return nil
}

type CompleteTaskRequest struct {
	state          protoimpl.MessageState `protogen:"open.v1"`
	Handle         *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	Outcome        CompletionOutcome      `protobuf:"varint,2,opt,name=outcome,proto3,enum=agentdock.worker.v1.CompletionOutcome" json:"outcome,omitempty"`
	WaitDurationMs int64                  `protobuf:"varint,3,opt,name=wait_duration_ms,json=waitDurationMs,proto3" json:"wait_duration_ms,omitempty"`
	unknownFields  protoimpl.UnknownFields
	sizeCache      protoimpl.SizeCache
}

func (x *CompleteTaskRequest) Reset() {
	*x = CompleteTaskRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[10]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *CompleteTaskRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*CompleteTaskRequest) ProtoMessage() {}

func (x *CompleteTaskRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[10]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use CompleteTaskRequest.ProtoReflect.Descriptor instead.
func (*CompleteTaskRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{10}
}

func (x *CompleteTaskRequest) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

func (x *CompleteTaskRequest) GetOutcome() CompletionOutcome {
	if x != nil {
		return x.Outcome
	}
	return CompletionOutcome_COMPLETION_OUTCOME_UNSPECIFIED
}

func (x *CompleteTaskRequest) GetWaitDurationMs() int64 {
	if x != nil {
		return x.WaitDurationMs
	}
	return 0
}

type CompleteTaskResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Version       int64                  `protobuf:"varint,1,opt,name=version,proto3" json:"version,omitempty"`
	State         string                 `protobuf:"bytes,2,opt,name=state,proto3" json:"state,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *CompleteTaskResponse) Reset() {
	*x = CompleteTaskResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[11]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *CompleteTaskResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*CompleteTaskResponse) ProtoMessage() {}

func (x *CompleteTaskResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[11]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use CompleteTaskResponse.ProtoReflect.Descriptor instead.
func (*CompleteTaskResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{11}
}

func (x *CompleteTaskResponse) GetVersion() int64 {
	if x != nil {
		return x.Version
	}
	return 0
}

func (x *CompleteTaskResponse) GetState() string {
	if x != nil {
		return x.State
	}
	return ""
}

type ReapExpiredRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Limit         int32                  `protobuf:"varint,1,opt,name=limit,proto3" json:"limit,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ReapExpiredRequest) Reset() {
	*x = ReapExpiredRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[12]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ReapExpiredRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ReapExpiredRequest) ProtoMessage() {}

func (x *ReapExpiredRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[12]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ReapExpiredRequest.ProtoReflect.Descriptor instead.
func (*ReapExpiredRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{12}
}

func (x *ReapExpiredRequest) GetLimit() int32 {
	if x != nil {
		return x.Limit
	}
	return 0
}

type ReapExpiredResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Reaped        int32                  `protobuf:"varint,1,opt,name=reaped,proto3" json:"reaped,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ReapExpiredResponse) Reset() {
	*x = ReapExpiredResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[13]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ReapExpiredResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ReapExpiredResponse) ProtoMessage() {}

func (x *ReapExpiredResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[13]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ReapExpiredResponse.ProtoReflect.Descriptor instead.
func (*ReapExpiredResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{13}
}

func (x *ReapExpiredResponse) GetReaped() int32 {
	if x != nil {
		return x.Reaped
	}
	return 0
}

type ClaimedTask struct {
	state              protoimpl.MessageState `protogen:"open.v1"`
	RunId              string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	TaskKey            string                 `protobuf:"bytes,2,opt,name=task_key,json=taskKey,proto3" json:"task_key,omitempty"`
	WorkflowId         string                 `protobuf:"bytes,3,opt,name=workflow_id,json=workflowId,proto3" json:"workflow_id,omitempty"`
	WorkflowVersion    int32                  `protobuf:"varint,4,opt,name=workflow_version,json=workflowVersion,proto3" json:"workflow_version,omitempty"`
	TaskDefinitionJson []byte                 `protobuf:"bytes,5,opt,name=task_definition_json,json=taskDefinitionJson,proto3" json:"task_definition_json,omitempty"`
	RunInputsJson      []byte                 `protobuf:"bytes,6,opt,name=run_inputs_json,json=runInputsJson,proto3" json:"run_inputs_json,omitempty"`
	unknownFields      protoimpl.UnknownFields
	sizeCache          protoimpl.SizeCache
}

func (x *ClaimedTask) Reset() {
	*x = ClaimedTask{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[14]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ClaimedTask) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ClaimedTask) ProtoMessage() {}

func (x *ClaimedTask) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[14]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ClaimedTask.ProtoReflect.Descriptor instead.
func (*ClaimedTask) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{14}
}

func (x *ClaimedTask) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

func (x *ClaimedTask) GetTaskKey() string {
	if x != nil {
		return x.TaskKey
	}
	return ""
}

func (x *ClaimedTask) GetWorkflowId() string {
	if x != nil {
		return x.WorkflowId
	}
	return ""
}

func (x *ClaimedTask) GetWorkflowVersion() int32 {
	if x != nil {
		return x.WorkflowVersion
	}
	return 0
}

func (x *ClaimedTask) GetTaskDefinitionJson() []byte {
	if x != nil {
		return x.TaskDefinitionJson
	}
	return nil
}

func (x *ClaimedTask) GetRunInputsJson() []byte {
	if x != nil {
		return x.RunInputsJson
	}
	return nil
}

type ReadCheckpointRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Handle        *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ReadCheckpointRequest) Reset() {
	*x = ReadCheckpointRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[15]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *ReadCheckpointRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*ReadCheckpointRequest) ProtoMessage() {}

func (x *ReadCheckpointRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[15]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use ReadCheckpointRequest.ProtoReflect.Descriptor instead.
func (*ReadCheckpointRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{15}
}

func (x *ReadCheckpointRequest) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

type SaveCheckpointRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Handle        *LeaseHandle           `protobuf:"bytes,1,opt,name=handle,proto3" json:"handle,omitempty"`
	Step          string                 `protobuf:"bytes,2,opt,name=step,proto3" json:"step,omitempty"`
	ResultJson    []byte                 `protobuf:"bytes,3,opt,name=result_json,json=resultJson,proto3" json:"result_json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *SaveCheckpointRequest) Reset() {
	*x = SaveCheckpointRequest{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[16]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *SaveCheckpointRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*SaveCheckpointRequest) ProtoMessage() {}

func (x *SaveCheckpointRequest) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[16]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use SaveCheckpointRequest.ProtoReflect.Descriptor instead.
func (*SaveCheckpointRequest) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{16}
}

func (x *SaveCheckpointRequest) GetHandle() *LeaseHandle {
	if x != nil {
		return x.Handle
	}
	return nil
}

func (x *SaveCheckpointRequest) GetStep() string {
	if x != nil {
		return x.Step
	}
	return ""
}

func (x *SaveCheckpointRequest) GetResultJson() []byte {
	if x != nil {
		return x.ResultJson
	}
	return nil
}

type Checkpoint struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Sequence      int64                  `protobuf:"varint,1,opt,name=sequence,proto3" json:"sequence,omitempty"`
	Step          string                 `protobuf:"bytes,2,opt,name=step,proto3" json:"step,omitempty"`
	Attempt       int32                  `protobuf:"varint,3,opt,name=attempt,proto3" json:"attempt,omitempty"`
	ResultJson    []byte                 `protobuf:"bytes,4,opt,name=result_json,json=resultJson,proto3" json:"result_json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Checkpoint) Reset() {
	*x = Checkpoint{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[17]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *Checkpoint) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*Checkpoint) ProtoMessage() {}

func (x *Checkpoint) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[17]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use Checkpoint.ProtoReflect.Descriptor instead.
func (*Checkpoint) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{17}
}

func (x *Checkpoint) GetSequence() int64 {
	if x != nil {
		return x.Sequence
	}
	return 0
}

func (x *Checkpoint) GetStep() string {
	if x != nil {
		return x.Step
	}
	return ""
}

func (x *Checkpoint) GetAttempt() int32 {
	if x != nil {
		return x.Attempt
	}
	return 0
}

func (x *Checkpoint) GetResultJson() []byte {
	if x != nil {
		return x.ResultJson
	}
	return nil
}

type CheckpointResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Checkpoint    *Checkpoint            `protobuf:"bytes,1,opt,name=checkpoint,proto3" json:"checkpoint,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *CheckpointResponse) Reset() {
	*x = CheckpointResponse{}
	mi := &file_worker_v1_coordinator_proto_msgTypes[18]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *CheckpointResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*CheckpointResponse) ProtoMessage() {}

func (x *CheckpointResponse) ProtoReflect() protoreflect.Message {
	mi := &file_worker_v1_coordinator_proto_msgTypes[18]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

// Deprecated: Use CheckpointResponse.ProtoReflect.Descriptor instead.
func (*CheckpointResponse) Descriptor() ([]byte, []int) {
	return file_worker_v1_coordinator_proto_rawDescGZIP(), []int{18}
}

func (x *CheckpointResponse) GetCheckpoint() *Checkpoint {
	if x != nil {
		return x.Checkpoint
	}
	return nil
}

var File_worker_v1_coordinator_proto protoreflect.FileDescriptor

const file_worker_v1_coordinator_proto_rawDesc = "" +
	"\n" +
	"\x1bworker/v1/coordinator.proto\x12\x13agentdock.worker.v1\x1a\x1fgoogle/protobuf/timestamp.proto\"t\n" +
	"\x15RegisterWorkerRequest\x12\x1b\n" +
	"\tworker_id\x18\x01 \x01(\tR\bworkerId\x12\x1a\n" +
	"\bcapacity\x18\x02 \x01(\x05R\bcapacity\x12\"\n" +
	"\fcapabilities\x18\x03 \x03(\tR\fcapabilities\"5\n" +
	"\x16RegisterWorkerResponse\x12\x1b\n" +
	"\tworker_id\x18\x01 \x01(\tR\bworkerId\"\x8c\x01\n" +
	"\x10ClaimTaskRequest\x12\x1b\n" +
	"\tworker_id\x18\x01 \x01(\tR\bworkerId\x12*\n" +
	"\x11lease_duration_ms\x18\x02 \x01(\x03R\x0fleaseDurationMs\x12/\n" +
	"\x13required_capability\x18\x03 \x01(\tR\x12requiredCapability\"{\n" +
	"\x11ClaimTaskResponse\x120\n" +
	"\x05lease\x18\x01 \x01(\v2\x1a.agentdock.worker.v1.LeaseR\x05lease\x124\n" +
	"\x04task\x18\x02 \x01(\v2 .agentdock.worker.v1.ClaimedTaskR\x04task\"\x8d\x01\n" +
	"\vLeaseHandle\x12\x17\n" +
	"\atask_id\x18\x01 \x01(\tR\x06taskId\x12\x1b\n" +
	"\tworker_id\x18\x02 \x01(\tR\bworkerId\x12\x18\n" +
	"\aattempt\x18\x03 \x01(\x03R\aattempt\x12\x14\n" +
	"\x05fence\x18\x04 \x01(\x03R\x05fence\x12\x18\n" +
	"\aversion\x18\x05 \x01(\x03R\aversion\"|\n" +
	"\x05Lease\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\x129\n" +
	"\n" +
	"expires_at\x18\x02 \x01(\v2\x1a.google.protobuf.TimestampR\texpiresAt\"y\n" +
	"\x11RenewLeaseRequest\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\x12*\n" +
	"\x11lease_duration_ms\x18\x02 \x01(\x03R\x0fleaseDurationMs\"F\n" +
	"\x12RenewLeaseResponse\x120\n" +
	"\x05lease\x18\x01 \x01(\v2\x1a.agentdock.worker.v1.LeaseR\x05lease\"L\n" +
	"\x10StartTaskRequest\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\"E\n" +
	"\x11StartTaskResponse\x120\n" +
	"\x05lease\x18\x01 \x01(\v2\x1a.agentdock.worker.v1.LeaseR\x05lease\"\xbb\x01\n" +
	"\x13CompleteTaskRequest\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\x12@\n" +
	"\aoutcome\x18\x02 \x01(\x0e2&.agentdock.worker.v1.CompletionOutcomeR\aoutcome\x12(\n" +
	"\x10wait_duration_ms\x18\x03 \x01(\x03R\x0ewaitDurationMs\"F\n" +
	"\x14CompleteTaskResponse\x12\x18\n" +
	"\aversion\x18\x01 \x01(\x03R\aversion\x12\x14\n" +
	"\x05state\x18\x02 \x01(\tR\x05state\"*\n" +
	"\x12ReapExpiredRequest\x12\x14\n" +
	"\x05limit\x18\x01 \x01(\x05R\x05limit\"-\n" +
	"\x13ReapExpiredResponse\x12\x16\n" +
	"\x06reaped\x18\x01 \x01(\x05R\x06reaped\"\xe5\x01\n" +
	"\vClaimedTask\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x19\n" +
	"\btask_key\x18\x02 \x01(\tR\ataskKey\x12\x1f\n" +
	"\vworkflow_id\x18\x03 \x01(\tR\n" +
	"workflowId\x12)\n" +
	"\x10workflow_version\x18\x04 \x01(\x05R\x0fworkflowVersion\x120\n" +
	"\x14task_definition_json\x18\x05 \x01(\fR\x12taskDefinitionJson\x12&\n" +
	"\x0frun_inputs_json\x18\x06 \x01(\fR\rrunInputsJson\"Q\n" +
	"\x15ReadCheckpointRequest\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\"\x86\x01\n" +
	"\x15SaveCheckpointRequest\x128\n" +
	"\x06handle\x18\x01 \x01(\v2 .agentdock.worker.v1.LeaseHandleR\x06handle\x12\x12\n" +
	"\x04step\x18\x02 \x01(\tR\x04step\x12\x1f\n" +
	"\vresult_json\x18\x03 \x01(\fR\n" +
	"resultJson\"w\n" +
	"\n" +
	"Checkpoint\x12\x1a\n" +
	"\bsequence\x18\x01 \x01(\x03R\bsequence\x12\x12\n" +
	"\x04step\x18\x02 \x01(\tR\x04step\x12\x18\n" +
	"\aattempt\x18\x03 \x01(\x05R\aattempt\x12\x1f\n" +
	"\vresult_json\x18\x04 \x01(\fR\n" +
	"resultJson\"U\n" +
	"\x12CheckpointResponse\x12?\n" +
	"\n" +
	"checkpoint\x18\x01 \x01(\v2\x1f.agentdock.worker.v1.CheckpointR\n" +
	"checkpoint*\xbd\x01\n" +
	"\x11CompletionOutcome\x12\"\n" +
	"\x1eCOMPLETION_OUTCOME_UNSPECIFIED\x10\x00\x12 \n" +
	"\x1cCOMPLETION_OUTCOME_SUCCEEDED\x10\x01\x12\x1d\n" +
	"\x19COMPLETION_OUTCOME_FAILED\x10\x02\x12 \n" +
	"\x1cCOMPLETION_OUTCOME_RETRYABLE\x10\x03\x12!\n" +
	"\x1dCOMPLETION_OUTCOME_WAIT_TIMER\x10\x042\xaa\x06\n" +
	"\x11WorkerCoordinator\x12i\n" +
	"\x0eRegisterWorker\x12*.agentdock.worker.v1.RegisterWorkerRequest\x1a+.agentdock.worker.v1.RegisterWorkerResponse\x12Z\n" +
	"\tClaimTask\x12%.agentdock.worker.v1.ClaimTaskRequest\x1a&.agentdock.worker.v1.ClaimTaskResponse\x12]\n" +
	"\n" +
	"RenewLease\x12&.agentdock.worker.v1.RenewLeaseRequest\x1a'.agentdock.worker.v1.RenewLeaseResponse\x12Z\n" +
	"\tStartTask\x12%.agentdock.worker.v1.StartTaskRequest\x1a&.agentdock.worker.v1.StartTaskResponse\x12c\n" +
	"\fCompleteTask\x12(.agentdock.worker.v1.CompleteTaskRequest\x1a).agentdock.worker.v1.CompleteTaskResponse\x12e\n" +
	"\x0eReadCheckpoint\x12*.agentdock.worker.v1.ReadCheckpointRequest\x1a'.agentdock.worker.v1.CheckpointResponse\x12e\n" +
	"\x0eSaveCheckpoint\x12*.agentdock.worker.v1.SaveCheckpointRequest\x1a'.agentdock.worker.v1.CheckpointResponse\x12`\n" +
	"\vReapExpired\x12'.agentdock.worker.v1.ReapExpiredRequest\x1a(.agentdock.worker.v1.ReapExpiredResponseBLZJgithub.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1;workerv1b\x06proto3"

var (
	file_worker_v1_coordinator_proto_rawDescOnce sync.Once
	file_worker_v1_coordinator_proto_rawDescData []byte
)

func file_worker_v1_coordinator_proto_rawDescGZIP() []byte {
	file_worker_v1_coordinator_proto_rawDescOnce.Do(func() {
		file_worker_v1_coordinator_proto_rawDescData = protoimpl.X.CompressGZIP(unsafe.Slice(unsafe.StringData(file_worker_v1_coordinator_proto_rawDesc), len(file_worker_v1_coordinator_proto_rawDesc)))
	})
	return file_worker_v1_coordinator_proto_rawDescData
}

var file_worker_v1_coordinator_proto_enumTypes = make([]protoimpl.EnumInfo, 1)
var file_worker_v1_coordinator_proto_msgTypes = make([]protoimpl.MessageInfo, 19)
var file_worker_v1_coordinator_proto_goTypes = []any{
	(CompletionOutcome)(0),         // 0: agentdock.worker.v1.CompletionOutcome
	(*RegisterWorkerRequest)(nil),  // 1: agentdock.worker.v1.RegisterWorkerRequest
	(*RegisterWorkerResponse)(nil), // 2: agentdock.worker.v1.RegisterWorkerResponse
	(*ClaimTaskRequest)(nil),       // 3: agentdock.worker.v1.ClaimTaskRequest
	(*ClaimTaskResponse)(nil),      // 4: agentdock.worker.v1.ClaimTaskResponse
	(*LeaseHandle)(nil),            // 5: agentdock.worker.v1.LeaseHandle
	(*Lease)(nil),                  // 6: agentdock.worker.v1.Lease
	(*RenewLeaseRequest)(nil),      // 7: agentdock.worker.v1.RenewLeaseRequest
	(*RenewLeaseResponse)(nil),     // 8: agentdock.worker.v1.RenewLeaseResponse
	(*StartTaskRequest)(nil),       // 9: agentdock.worker.v1.StartTaskRequest
	(*StartTaskResponse)(nil),      // 10: agentdock.worker.v1.StartTaskResponse
	(*CompleteTaskRequest)(nil),    // 11: agentdock.worker.v1.CompleteTaskRequest
	(*CompleteTaskResponse)(nil),   // 12: agentdock.worker.v1.CompleteTaskResponse
	(*ReapExpiredRequest)(nil),     // 13: agentdock.worker.v1.ReapExpiredRequest
	(*ReapExpiredResponse)(nil),    // 14: agentdock.worker.v1.ReapExpiredResponse
	(*ClaimedTask)(nil),            // 15: agentdock.worker.v1.ClaimedTask
	(*ReadCheckpointRequest)(nil),  // 16: agentdock.worker.v1.ReadCheckpointRequest
	(*SaveCheckpointRequest)(nil),  // 17: agentdock.worker.v1.SaveCheckpointRequest
	(*Checkpoint)(nil),             // 18: agentdock.worker.v1.Checkpoint
	(*CheckpointResponse)(nil),     // 19: agentdock.worker.v1.CheckpointResponse
	(*timestamppb.Timestamp)(nil),  // 20: google.protobuf.Timestamp
}
var file_worker_v1_coordinator_proto_depIdxs = []int32{
	6,  // 0: agentdock.worker.v1.ClaimTaskResponse.lease:type_name -> agentdock.worker.v1.Lease
	15, // 1: agentdock.worker.v1.ClaimTaskResponse.task:type_name -> agentdock.worker.v1.ClaimedTask
	5,  // 2: agentdock.worker.v1.Lease.handle:type_name -> agentdock.worker.v1.LeaseHandle
	20, // 3: agentdock.worker.v1.Lease.expires_at:type_name -> google.protobuf.Timestamp
	5,  // 4: agentdock.worker.v1.RenewLeaseRequest.handle:type_name -> agentdock.worker.v1.LeaseHandle
	6,  // 5: agentdock.worker.v1.RenewLeaseResponse.lease:type_name -> agentdock.worker.v1.Lease
	5,  // 6: agentdock.worker.v1.StartTaskRequest.handle:type_name -> agentdock.worker.v1.LeaseHandle
	6,  // 7: agentdock.worker.v1.StartTaskResponse.lease:type_name -> agentdock.worker.v1.Lease
	5,  // 8: agentdock.worker.v1.CompleteTaskRequest.handle:type_name -> agentdock.worker.v1.LeaseHandle
	0,  // 9: agentdock.worker.v1.CompleteTaskRequest.outcome:type_name -> agentdock.worker.v1.CompletionOutcome
	5,  // 10: agentdock.worker.v1.ReadCheckpointRequest.handle:type_name -> agentdock.worker.v1.LeaseHandle
	5,  // 11: agentdock.worker.v1.SaveCheckpointRequest.handle:type_name -> agentdock.worker.v1.LeaseHandle
	18, // 12: agentdock.worker.v1.CheckpointResponse.checkpoint:type_name -> agentdock.worker.v1.Checkpoint
	1,  // 13: agentdock.worker.v1.WorkerCoordinator.RegisterWorker:input_type -> agentdock.worker.v1.RegisterWorkerRequest
	3,  // 14: agentdock.worker.v1.WorkerCoordinator.ClaimTask:input_type -> agentdock.worker.v1.ClaimTaskRequest
	7,  // 15: agentdock.worker.v1.WorkerCoordinator.RenewLease:input_type -> agentdock.worker.v1.RenewLeaseRequest
	9,  // 16: agentdock.worker.v1.WorkerCoordinator.StartTask:input_type -> agentdock.worker.v1.StartTaskRequest
	11, // 17: agentdock.worker.v1.WorkerCoordinator.CompleteTask:input_type -> agentdock.worker.v1.CompleteTaskRequest
	16, // 18: agentdock.worker.v1.WorkerCoordinator.ReadCheckpoint:input_type -> agentdock.worker.v1.ReadCheckpointRequest
	17, // 19: agentdock.worker.v1.WorkerCoordinator.SaveCheckpoint:input_type -> agentdock.worker.v1.SaveCheckpointRequest
	13, // 20: agentdock.worker.v1.WorkerCoordinator.ReapExpired:input_type -> agentdock.worker.v1.ReapExpiredRequest
	2,  // 21: agentdock.worker.v1.WorkerCoordinator.RegisterWorker:output_type -> agentdock.worker.v1.RegisterWorkerResponse
	4,  // 22: agentdock.worker.v1.WorkerCoordinator.ClaimTask:output_type -> agentdock.worker.v1.ClaimTaskResponse
	8,  // 23: agentdock.worker.v1.WorkerCoordinator.RenewLease:output_type -> agentdock.worker.v1.RenewLeaseResponse
	10, // 24: agentdock.worker.v1.WorkerCoordinator.StartTask:output_type -> agentdock.worker.v1.StartTaskResponse
	12, // 25: agentdock.worker.v1.WorkerCoordinator.CompleteTask:output_type -> agentdock.worker.v1.CompleteTaskResponse
	19, // 26: agentdock.worker.v1.WorkerCoordinator.ReadCheckpoint:output_type -> agentdock.worker.v1.CheckpointResponse
	19, // 27: agentdock.worker.v1.WorkerCoordinator.SaveCheckpoint:output_type -> agentdock.worker.v1.CheckpointResponse
	14, // 28: agentdock.worker.v1.WorkerCoordinator.ReapExpired:output_type -> agentdock.worker.v1.ReapExpiredResponse
	21, // [21:29] is the sub-list for method output_type
	13, // [13:21] is the sub-list for method input_type
	13, // [13:13] is the sub-list for extension type_name
	13, // [13:13] is the sub-list for extension extendee
	0,  // [0:13] is the sub-list for field type_name
}

func init() { file_worker_v1_coordinator_proto_init() }
func file_worker_v1_coordinator_proto_init() {
	if File_worker_v1_coordinator_proto != nil {
		return
	}
	type x struct{}
	out := protoimpl.TypeBuilder{
		File: protoimpl.DescBuilder{
			GoPackagePath: reflect.TypeOf(x{}).PkgPath(),
			RawDescriptor: unsafe.Slice(unsafe.StringData(file_worker_v1_coordinator_proto_rawDesc), len(file_worker_v1_coordinator_proto_rawDesc)),
			NumEnums:      1,
			NumMessages:   19,
			NumExtensions: 0,
			NumServices:   1,
		},
		GoTypes:           file_worker_v1_coordinator_proto_goTypes,
		DependencyIndexes: file_worker_v1_coordinator_proto_depIdxs,
		EnumInfos:         file_worker_v1_coordinator_proto_enumTypes,
		MessageInfos:      file_worker_v1_coordinator_proto_msgTypes,
	}.Build()
	File_worker_v1_coordinator_proto = out.File
	file_worker_v1_coordinator_proto_goTypes = nil
	file_worker_v1_coordinator_proto_depIdxs = nil
}
